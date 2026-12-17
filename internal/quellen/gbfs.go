package quellen

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/oepnvnet/server/internal/abruf"
	"github.com/oepnvnet/server/internal/einstellungen"
)

// GBFS zeichnet alle Sharing-Systeme eines Landes auf. Grundlage ist der GBFS-Katalog von
// MobilityData (systems.csv). Je System wird gbfs.json gelesen; die darin genannten Feeds werden
// abgerufen: häufige in jedem Takt, alle übrigen im Abstand gbfs_selten_abstand.
type GBFS struct {
	e         einstellungen.Quelle
	h         Holer
	feeds     map[string][]gbfsFeed // je Auto-Discovery-URL
	geladenAm time.Time
	selten    map[string]time.Time // ohne Gedächtnis des Abrufs
}

type gbfsFeed struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

func NeuGBFS(e einstellungen.Quelle, h Holer) (*GBFS, error) {
	if len(e.GBFSLaender) == 0 || len(e.GBFSHaeufig) == 0 {
		return nil, fmt.Errorf("gbfs_laender und gbfs_haeufig dürfen nicht leer sein")
	}
	return &GBFS{e: e, h: h, selten: map[string]time.Time{}}, nil
}

func (q *GBFS) Anfragen(ctx context.Context, jetzt time.Time) ([]abruf.Anfrage, error) {
	if err := q.ladeSysteme(ctx, jetzt); err != nil {
		return nil, err
	}
	gedaechtnis, _ := q.h.(versuchsGedaechtnis)
	var a []abruf.Anfrage
	for _, feeds := range q.feeds {
		for _, f := range feeds {
			if slices.Contains(q.e.GBFSAusschluss, f.Name) || f.URL == "" {
				continue
			}
			if !slices.Contains(q.e.GBFSHaeufig, f.Name) {
				letzter := q.selten[f.URL]
				if gedaechtnis != nil {
					letzter = gedaechtnis.LetzterVersuch(f.URL)
				}
				if jetzt.Sub(letzter) < q.e.GBFSSeltenAbstand.D() {
					continue
				}
				q.selten[f.URL] = jetzt
			}
			a = append(a, abruf.Anfrage{Strom: f.URL, URL: f.URL, Zugang: q.e.Zugang})
		}
	}
	slices.SortFunc(a, func(x, y abruf.Anfrage) int { return strings.Compare(x.URL, y.URL) })
	if len(a) == 0 {
		return nil, fmt.Errorf("GBFS: kein System aus %s lieferte Feeds. gbfs_laender und index_url prüfen.", q.e.IndexURL)
	}
	return a, nil
}

// ladeSysteme liest den Katalog und je System gbfs.json, höchstens im Abstand index_abstand.
func (q *GBFS) ladeSysteme(ctx context.Context, jetzt time.Time) error {
	if q.feeds != nil && jetzt.Sub(q.geladenAm) < q.e.IndexAbstand.D() {
		return nil
	}
	erg, err := q.h.Hole(ctx, abruf.Anfrage{Strom: "index:" + q.e.IndexURL, URL: q.e.IndexURL, Unbedingt: true})
	if err != nil {
		if q.feeds != nil {
			q.geladenAm = jetzt
			return nil
		}
		return fmt.Errorf("GBFS-Katalog %s lässt sich nicht laden: %w", q.e.IndexURL, err)
	}
	urls, err := leseGBFSKatalog(erg.Inhalt, q.e.GBFSLaender)
	if err != nil {
		return err
	}
	feeds := map[string][]gbfsFeed{}
	for _, u := range urls {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		d, err := q.h.Hole(ctx, abruf.Anfrage{Strom: "gbfs:" + u, URL: u, Zugang: q.e.Zugang, Unbedingt: true})
		if err != nil {
			continue // totes System im Katalog; beim nächsten Laden erneut versuchen
		}
		if f, err := leseGBFSFeeds(d.Inhalt); err == nil {
			feeds[u] = f
		}
	}
	if len(feeds) == 0 && q.feeds != nil {
		q.geladenAm = jetzt
		return nil
	}
	q.feeds, q.geladenAm = feeds, jetzt
	return nil
}

// leseGBFSKatalog liefert die Auto-Discovery-URLs der Systeme ohne Anmeldung in den Ländern.
// Spaltennamen gibt das Format des Katalogs vor.
func leseGBFSKatalog(b []byte, laender []string) ([]string, error) {
	r := csv.NewReader(bytes.NewReader(b))
	r.FieldsPerRecord = -1
	zeilen, err := r.ReadAll()
	if err != nil || len(zeilen) < 2 {
		return nil, fmt.Errorf("GBFS-Katalog ist keine lesbare CSV-Datei: %v. index_url prüfen.", err)
	}
	spalte := map[string]int{}
	for i, n := range zeilen[0] {
		spalte[strings.TrimSpace(n)] = i
	}
	land, okL := spalte["Country Code"]
	url, okU := spalte["Auto-Discovery URL"]
	auth, okA := spalte["Authentication Type"]
	if !okL || !okU || !okA {
		return nil, fmt.Errorf("GBFS-Katalog hat ein unbekanntes Format: Spalten Country Code, Auto-Discovery URL und Authentication Type fehlen.")
	}
	var urls []string
	for _, z := range zeilen[1:] {
		if len(z) <= max(land, url, auth) || !slices.Contains(laender, strings.TrimSpace(z[land])) || strings.TrimSpace(z[auth]) != "" {
			continue
		}
		urls = append(urls, strings.TrimSpace(z[url]))
	}
	slices.Sort(urls)
	return slices.Compact(urls), nil
}

// leseGBFSFeeds liest die Feed-Liste aus gbfs.json (Version 3: data.feeds, Version 2: data.<sprache>.feeds,
// bevorzugt de, dann en, sonst die erste Sprache).
func leseGBFSFeeds(b []byte) ([]gbfsFeed, error) {
	var d struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, err
	}
	if roh, ok := d.Data["feeds"]; ok {
		var f []gbfsFeed
		return f, json.Unmarshal(roh, &f)
	}
	sprachen := make([]string, 0, len(d.Data))
	for k := range d.Data {
		sprachen = append(sprachen, k)
	}
	slices.Sort(sprachen)
	for _, bevorzugt := range []string{"de", "en"} {
		if slices.Contains(sprachen, bevorzugt) {
			sprachen = append([]string{bevorzugt}, sprachen...)
			break
		}
	}
	for _, s := range sprachen {
		var v struct {
			Feeds []gbfsFeed `json:"feeds"`
		}
		if json.Unmarshal(d.Data[s], &v) == nil && len(v.Feeds) > 0 {
			return v.Feeds, nil
		}
	}
	return nil, fmt.Errorf("gbfs.json enthält keine Feeds")
}
