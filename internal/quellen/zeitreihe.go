package quellen

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/oepnvnet/server/internal/abruf"
	"github.com/oepnvnet/server/internal/einstellungen"
)

// Zeitreihe ruft je Zeitpunkt eine Datei ab, deren Adresse die Zeit trägt (RADOLAN je Stunde, WarnWetter je Tag).
// Jede Datei ist ein eigener Strom und kommt genau einmal: gelungene Ströme fragt die Quelle nicht wieder.
type Zeitreihe struct {
	e einstellungen.Quelle
	h Holer
}

func NeuZeitreihe(e einstellungen.Quelle, h Holer) *Zeitreihe { return &Zeitreihe{e: e, h: h} }

// Anfragen liefert die Zeitpunkte der letzten rueckschau, die mindestens verzug alt sind und noch nie gelangen,
// älteste zuerst.
func (q *Zeitreihe) Anfragen(_ context.Context, jetzt time.Time) ([]abruf.Anfrage, error) {
	bis := jetzt.Add(-q.e.Verzug.D())
	von := jetzt.Add(-q.e.Rueckschau.D())
	gedaechtnis, _ := q.h.(erfolgsGedaechtnis)
	var a []abruf.Anfrage
	for _, t := range Zeitpunkte(von, bis, q.e.Schritt.D()) {
		for _, v := range q.e.URLs {
			u := ZeitAdresse(v, t)
			if gedaechtnis != nil && gedaechtnis.Erfolgreich(u) {
				continue
			}
			a = append(a, abruf.Anfrage{Strom: u, URL: u, Zugang: q.e.Zugang})
		}
	}
	return a, nil
}

// NachtragAnfragen liefert jede Datei von von bis bis (Tage, beide eingeschlossen), soweit sie verzug alt ist.
func (q *Zeitreihe) NachtragAnfragen(_ context.Context, von, bis, jetzt time.Time) ([]abruf.Anfrage, error) {
	ende := bis.AddDate(0, 0, 1).Add(-time.Second)
	if g := jetzt.Add(-q.e.Verzug.D()); g.Before(ende) {
		ende = g
	}
	var a []abruf.Anfrage
	for _, t := range Zeitpunkte(von.Add(-time.Nanosecond), ende, q.e.Schritt.D()) {
		for _, v := range q.e.URLs {
			u := ZeitAdresse(v, t)
			a = append(a, abruf.Anfrage{Strom: u, URL: u, Zugang: q.e.Zugang})
		}
	}
	return a, nil
}

// Zeitpunkte liefert alle Vielfachen von schritt (ab der Unix-Epoche, UTC) in (von, bis], aufsteigend.
func Zeitpunkte(von, bis time.Time, schritt time.Duration) []time.Time {
	if schritt <= 0 || !bis.After(von) {
		return nil
	}
	var z []time.Time
	for t := bis.UTC().Truncate(schritt); t.After(von); t = t.Add(-schritt) {
		z = append(z, t)
	}
	for i, j := 0, len(z)-1; i < j; i, j = i+1, j-1 {
		z[i], z[j] = z[j], z[i]
	}
	return z
}

// ZeitAdresse setzt die Zeit t (UTC) in die Platzhalter {JJJJ}, {JJ}, {MM}, {TT}, {hh}, {mm} ein.
func ZeitAdresse(vorlage string, t time.Time) string {
	t = t.UTC()
	return strings.NewReplacer(
		"{JJJJ}", fmt.Sprintf("%04d", t.Year()), "{JJ}", fmt.Sprintf("%02d", t.Year()%100),
		"{MM}", fmt.Sprintf("%02d", int(t.Month())), "{TT}", fmt.Sprintf("%02d", t.Day()),
		"{hh}", fmt.Sprintf("%02d", t.Hour()), "{mm}", fmt.Sprintf("%02d", t.Minute()),
	).Replace(vorlage)
}
