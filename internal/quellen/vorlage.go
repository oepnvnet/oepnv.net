package quellen

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/oepnvnet/server/internal/abruf"
	"github.com/oepnvnet/server/internal/einstellungen"
)

// versuchsGedaechtnis kennt den letzten Abrufversuch je Strom (*abruf.Client).
type versuchsGedaechtnis interface {
	LetzterVersuch(strom string) time.Time
}

// erfolgsGedaechtnis kennt Ströme, die schon einmal erfolgreich abgerufen wurden (*abruf.Client).
type erfolgsGedaechtnis interface {
	Erfolgreich(strom string) bool
}

// Vorlage ruft eine Übersicht ab, liest per Muster Schlüssel heraus und bildet daraus je
// Schlüssel und URL-Vorlage einen Abruf. Beispiele: Autobahnen der Autobahn-API, Dateien eines
// Verzeichnisses beim DWD.
type Vorlage struct {
	e          einstellungen.Quelle
	h          Holer
	muster     *regexp.Regexp
	schluessel []string
	geladenAm  time.Time
	pos        int // Rotation ohne Gedächtnis
}

func NeuVorlage(e einstellungen.Quelle, h Holer) (*Vorlage, error) {
	m, err := regexp.Compile(e.IndexMuster)
	if err != nil || m.NumSubexp() < 1 {
		return nil, fmt.Errorf("index_muster %q ist kein gültiger regulärer Ausdruck mit Klammergruppe", e.IndexMuster)
	}
	return &Vorlage{e: e, h: h, muster: m}, nil
}

func (q *Vorlage) Anfragen(ctx context.Context, jetzt time.Time) ([]abruf.Anfrage, error) {
	if err := q.ladeIndex(ctx, jetzt); err != nil {
		return nil, err
	}
	if len(q.schluessel) == 0 {
		return nil, fmt.Errorf("Übersicht %s enthält keine Schlüssel zum Muster %q. index_muster prüfen oder die Übersicht im Browser ansehen.", q.e.IndexURL, q.e.IndexMuster)
	}
	gedaechtnis, _ := q.h.(erfolgsGedaechtnis)
	var a []abruf.Anfrage
	// Adressen ohne Schlüssel einmal je Takt (etwa die Liste der Stationen eines DWD-Verzeichnisses)
	for _, v := range q.e.URLs {
		if !strings.Contains(v, "{schluessel}") {
			a = append(a, abruf.Anfrage{Strom: v, URL: v, Zugang: q.e.Zugang})
		}
	}
	for _, k := range q.schluessel {
		for _, v := range q.e.URLs {
			if !strings.Contains(v, "{schluessel}") {
				continue
			}
			u := strings.ReplaceAll(v, "{schluessel}", url.PathEscape(k))
			if q.e.NurNeue && gedaechtnis != nil && gedaechtnis.Erfolgreich(u) {
				continue
			}
			a = append(a, abruf.Anfrage{Strom: u, URL: u, Zugang: q.e.Zugang})
		}
	}
	if q.e.Rotieren {
		a = q.rotiere(a)
	}
	return a, nil
}

// rotiere wählt pro_takt Abrufe: mit Gedächtnis die mit dem ältesten Versuch (nie versuchte zuerst),
// sonst reihum. So setzt ein langer Durchlauf nach einem Neustart fort, und Fehlschläge blockieren nichts.
func (q *Vorlage) rotiere(a []abruf.Anfrage) []abruf.Anfrage {
	n := min(q.e.ProTakt, len(a))
	if g, ok := q.h.(versuchsGedaechtnis); ok {
		slices.SortStableFunc(a, func(x, y abruf.Anfrage) int { return g.LetzterVersuch(x.Strom).Compare(g.LetzterVersuch(y.Strom)) })
		return a[:n]
	}
	auswahl := make([]abruf.Anfrage, 0, n)
	for i := 0; i < n; i++ {
		auswahl = append(auswahl, a[(q.pos+i)%len(a)])
	}
	q.pos = (q.pos + n) % len(a)
	return auswahl
}

func (q *Vorlage) ladeIndex(ctx context.Context, jetzt time.Time) error {
	if q.schluessel != nil && jetzt.Sub(q.geladenAm) < q.e.IndexAbstand.D() {
		return nil
	}
	erg, err := q.h.Hole(ctx, abruf.Anfrage{Strom: "index:" + q.e.IndexURL, URL: q.e.IndexURL, Zugang: q.e.Zugang, Unbedingt: q.schluessel == nil})
	if err == nil && erg.Unveraendert && q.schluessel != nil {
		q.geladenAm = jetzt
		return nil
	}
	if err != nil {
		if q.schluessel != nil {
			q.geladenAm = jetzt // bisherige Schlüssel weiter nutzen, nächster Versuch nach dem Abstand
			return nil
		}
		return fmt.Errorf("Übersicht %s lässt sich nicht laden: %w", q.e.IndexURL, err)
	}
	var s []string
	for _, m := range q.muster.FindAllSubmatch(erg.Inhalt, -1) {
		s = append(s, string(m[1]))
	}
	slices.Sort(s)
	if len(s) == 0 {
		return nil // nichts übernehmen; der nächste Takt lädt die Übersicht erneut
	}
	q.schluessel = slices.Compact(s)
	q.geladenAm = jetzt
	return nil
}

// NachtragAnfragen liefert die Abrufe für die Geschichte: nachtrag_urls mit den Schlüsseln aus nachtrag_index_url
// (Muster index_muster), Adressen ohne {schluessel} einmal. Ohne nachtrag_urls dieselben Abrufe wie ein Takt.
func (q *Vorlage) NachtragAnfragen(ctx context.Context, _, _, jetzt time.Time) ([]abruf.Anfrage, error) {
	if len(q.e.NachtragURLs) == 0 {
		return q.Anfragen(ctx, jetzt)
	}
	n := *q
	n.e.IndexURL, n.e.URLs, n.e.NurNeue, n.e.Rotieren = q.e.NachtragIndexURL, q.e.NachtragURLs, false, false
	if n.e.IndexURL == "" {
		n.e.IndexURL = q.e.IndexURL
	}
	n.schluessel = nil
	return n.Anfragen(ctx, jetzt)
}
