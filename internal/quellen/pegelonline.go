package quellen

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/oepnvnet/server/internal/abruf"
	"github.com/oepnvnet/server/internal/einstellungen"
)

// Pegelonline ruft die Übersicht aller Pegel ab (gespeichert, für Orte und Lage) und je Pegel die Messwerte der
// Zeitreihen aus zeitreihen. Ein Strom, der noch nie gelang, fragt den Zeitraum erstabruf (die API hält 31 Tage),
// danach folgeabruf. Der Strom ist die Adresse ohne Zeitraum; so bleibt das Gedächtnis über die Wechsel gleich.
type Pegelonline struct {
	e         einstellungen.Quelle
	h         Holer
	pegel     []pegel
	geladenAm time.Time
}

type pegel struct {
	uuid   string
	reihen []string
}

func NeuPegelonline(e einstellungen.Quelle, h Holer) *Pegelonline { return &Pegelonline{e: e, h: h} }

func (q *Pegelonline) Anfragen(ctx context.Context, jetzt time.Time) ([]abruf.Anfrage, error) {
	if err := q.ladeIndex(ctx, jetzt); err != nil {
		return nil, err
	}
	gedaechtnis, _ := q.h.(erfolgsGedaechtnis)
	return q.plane(func(strom string) string {
		if gedaechtnis != nil && gedaechtnis.Erfolgreich(strom) {
			return q.e.Folgeabruf
		}
		return q.e.Erstabruf
	}), nil
}

// NachtragAnfragen fragt jeden Pegel nach dem ganzen Zeitraum erstabruf; von und bis spielen keine Rolle, mehr hält
// die API nicht.
func (q *Pegelonline) NachtragAnfragen(ctx context.Context, _, _, jetzt time.Time) ([]abruf.Anfrage, error) {
	if err := q.ladeIndex(ctx, jetzt); err != nil {
		return nil, err
	}
	return q.plane(func(string) string { return q.e.Erstabruf }), nil
}

func (q *Pegelonline) plane(zeitraum func(strom string) string) []abruf.Anfrage {
	a := []abruf.Anfrage{{Strom: q.e.IndexURL, URL: q.e.IndexURL, Zugang: q.e.Zugang}}
	for _, p := range q.pegel {
		for _, r := range q.e.Zeitreihen {
			if !slices.Contains(p.reihen, r) {
				continue
			}
			strom := q.e.BasisURL + "stations/" + url.PathEscape(p.uuid) + "/" + url.PathEscape(r) + "/measurements.json"
			a = append(a, abruf.Anfrage{Strom: strom, URL: strom + "?start=" + url.QueryEscape(zeitraum(strom)), Zugang: q.e.Zugang})
		}
	}
	return a
}

func (q *Pegelonline) ladeIndex(ctx context.Context, jetzt time.Time) error {
	if q.pegel != nil && jetzt.Sub(q.geladenAm) < q.e.IndexAbstand.D() {
		return nil
	}
	erg, err := q.h.Hole(ctx, abruf.Anfrage{Strom: "index:" + q.e.IndexURL, URL: q.e.IndexURL, Zugang: q.e.Zugang, Unbedingt: true})
	if err != nil {
		if q.pegel != nil {
			q.geladenAm = jetzt
			return nil
		}
		return fmt.Errorf("Übersicht der Pegel %s lässt sich nicht laden: %w", q.e.IndexURL, err)
	}
	p, err := PegelAusUebersicht(erg.Inhalt)
	if err != nil {
		return err
	}
	if len(p) == 0 {
		return fmt.Errorf("Übersicht der Pegel %s enthält keinen Pegel. Adresse im Browser prüfen.", q.e.IndexURL)
	}
	q.pegel, q.geladenAm = p, jetzt
	return nil
}

// PegelAusUebersicht liest die Pegel und ihre Zeitreihen aus stations.json?includeTimeseries=true.
func PegelAusUebersicht(b []byte) ([]pegel, error) {
	var roh []struct {
		UUID       string `json:"uuid"`
		Timeseries []struct {
			Shortname string `json:"shortname"`
		} `json:"timeseries"`
	}
	if err := json.Unmarshal(b, &roh); err != nil {
		return nil, fmt.Errorf("Übersicht der Pegel ist kein JSON wie erwartet: %w", err)
	}
	var p []pegel
	for _, s := range roh {
		if strings.TrimSpace(s.UUID) == "" {
			continue
		}
		x := pegel{uuid: s.UUID}
		for _, t := range s.Timeseries {
			x.reihen = append(x.reihen, t.Shortname)
		}
		p = append(p, x)
	}
	return p, nil
}
