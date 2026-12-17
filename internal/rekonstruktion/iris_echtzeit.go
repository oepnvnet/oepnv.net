package rekonstruktion

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/oepnvnet/server/internal/datenbank"
)

// Echtzeit aus IRIS (DB): Ist-Zeiten und Ausfälle je Bahnhof für Fahrten ohne Echtzeit einer Quelle mit höherem
// Rang, vor allem den Fernverkehr der DB, für den die GTFS-RT-Quellen kaum Ist-Zeiten liefern. IRIS kennt keine
// Trip-IDs; eine Meldung findet ihre Fahrt über Zugnummer (trip_short_name) und Soll-Minute am Halt. Derselbe Zug
// ist zur selben geplanten Minute nur an einem Halt; Schlüssel, die auf mehrere Fahrten passen, bleiben ungenutzt.

// irisZeile ist eine Meldung aus IRIS zu einem Halt: Zugnummer, Soll und Ist (Unix-Sekunden, Ist 0: ohne Angabe),
// Abrufzeit, Ankunft oder Abfahrt und ob der Halt ausfällt.
type irisZeile struct {
	zug       string
	soll, ist int64
	t         uint32
	abfahrt   bool
	ausfall   bool
}

// irisSchluessel ist Zugnummer und Soll-Minute (Unix-Sekunden / 60).
type irisSchluessel struct {
	zug    string
	minute int64
}

// irisZiel ist Fahrt und Position im Fahrplan; f < 0: mehrdeutig.
type irisZiel struct{ f, pos int32 }

// irisIndex ordnet je Fahrt des Tages d mit Zugnummer in den Verkehrsklassen klassen jeder Soll-Ankunft und
// -Abfahrt ihre Position zu.
func irisIndex(p *Fahrplan, d Datum, klassen []string) map[irisSchluessel]irisZiel {
	basis := d.Basis(p.Zone)
	idx := map[irisSchluessel]irisZiel{}
	setze := func(k irisSchluessel, z irisZiel) {
		if alt, ok := idx[k]; ok && alt != z {
			idx[k] = irisZiel{-1, -1}
			return
		}
		idx[k] = z
	}
	for _, f := range p.Aktiv(d) {
		x := p.Fahrten[f]
		if x.Nummer == "" || x.OhneSollzeiten || !slices.Contains(klassen, Verkehrsklasse(p.Linien[x.Linie].Typ)) {
			continue
		}
		a, e := p.Positionen(f)
		for k := a; k < e; k++ {
			ziel := irisZiel{f, k - a}
			setze(irisSchluessel{x.Nummer, (basis + int64(p.An[k])) / 60}, ziel)
			if p.Ab[k] != p.An[k] {
				setze(irisSchluessel{x.Nummer, (basis + int64(p.Ab[k])) / 60}, ziel)
			}
		}
	}
	return idx
}

// irisErgebnis zählt, was mit den Meldungen geschah.
type irisErgebnis struct {
	Zugeordnet, Mehrdeutig, OhneFahrt int
}

// fuegeIRIS übernimmt Meldungen aus IRIS in die Zeitleiste: je Fahrt die Positionen mit Ist-Zeit oder Ausfall
// (Halt-Status 1). Fahrten mit Echtzeit einer Quelle mit höherem Rang behalten diese (FuegePositionen).
func (z *Zeitleiste) fuegeIRIS(p *Fahrplan, quelle string, idx map[irisSchluessel]irisZiel, zeilen []irisZeile) irisErgebnis {
	type halt struct {
		pos     int32
		t       uint32
		an, ab  int64
		ausfall bool
	}
	var e irisErgebnis
	je := map[int32][]halt{}
	for _, x := range zeilen {
		ziel, ok := idx[irisSchluessel{x.zug, x.soll / 60}]
		switch {
		case !ok:
			e.OhneFahrt++
			continue
		case ziel.f < 0:
			e.Mehrdeutig++
			continue
		}
		e.Zugeordnet++
		h := halt{pos: ziel.pos, t: x.t, ausfall: x.ausfall}
		if x.abfahrt {
			h.ab = x.ist
		} else {
			h.an = x.ist
		}
		je[ziel.f] = append(je[ziel.f], h)
	}
	for f, hs := range je {
		pos, t := make([]int32, len(hs)), make([]uint32, len(hs))
		an, ab := make([]int64, len(hs)), make([]int64, len(hs))
		hst, fst := make([]uint8, len(hs)), make([]uint8, len(hs))
		for i, h := range hs {
			pos[i], t[i], an[i], ab[i] = h.pos, h.t, h.an, h.ab
			if h.ausfall {
				hst[i] = 1 // ausgelassen
			}
		}
		z.FuegePositionen(p, quelle, f, pos, t, an, ab, hst, fst)
	}
	return e
}

var abfrageLadeIris = datenbank.Benenne("lade_iris")

// ladeIRIS lädt neue Meldungen aus IRIS (iris_aenderung mit Zugnummer und Soll aus iris_plan) für die Gattungen
// eq.Kategorien und ordnet sie den Fahrten des Tages zu. Der Index der Fahrten entsteht einmal je Zeitleiste.
func (q CHQuelle) ladeIRIS(ctx context.Context, p *Fahrplan, z *Zeitleiste, eq Echtzeitquelle) error {
	z.mu.Lock()
	if z.irisIdx == nil || z.irisPlan != p {
		z.irisIdx, z.irisPlan = irisIndex(p, z.Datum, eq.Klassen), p
	}
	idx := z.irisIdx
	z.mu.Unlock()
	ab := time.Unix(int64(z.Stand(eq.Name)), 0).UTC()
	tag := z.Datum.Zeit()
	// betriebstag in IRIS ist der Kalendertag des Halts; ein Betriebstag reicht über Mitternacht hinaus
	rows, err := q.CH.Zeilen(ctx, abfrageLadeIris, `SELECT p.zugnummer, toInt64(toUnixTimestamp(if(c.art = 'dp', p.soll_ab, p.soll_an))), ifNull(toInt64(toUnixTimestamp(c.ist_zeit)), toInt64(0)),
		toUInt32(toUnixTimestamp(c.abgerufen)), c.art = 'dp', c.status = 'c'
		FROM iris_aenderung AS c
		INNER JOIN (SELECT eva, iris_id, argMax(zugnummer, abgerufen) AS zugnummer, argMax(soll_an, abgerufen) AS soll_an, argMax(soll_ab, abgerufen) AS soll_ab
			FROM iris_plan WHERE betriebstag BETWEEN @von AND @bis AND kategorie IN (@kategorien) GROUP BY eva, iris_id) AS p
			ON p.eva = c.eva AND p.iris_id = c.iris_id
		WHERE c.betriebstag BETWEEN @von AND @bis AND c.abgerufen >= @ab AND c.art IN ('ar', 'dp')
			AND if(c.art = 'dp', p.soll_ab, p.soll_an) IS NOT NULL AND (c.ist_zeit IS NOT NULL OR c.status = 'c')`,
		clickhouse.Named("von", tag), clickhouse.Named("bis", tag.AddDate(0, 0, 1)), clickhouse.Named("kategorien", eq.Kategorien), clickhouse.Named("ab", ab))
	if err != nil {
		return fmt.Errorf("Echtzeit aus IRIS für den %s lässt sich nicht laden: %w", z.Datum, err)
	}
	defer rows.Close()
	var zeilen []irisZeile
	var hoechste uint32
	for rows.Next() {
		var x irisZeile
		if err := rows.Scan(&x.zug, &x.soll, &x.ist, &x.t, &x.abfahrt, &x.ausfall); err != nil {
			return fmt.Errorf("Echtzeit aus IRIS für den %s ist nicht lesbar: %w", z.Datum, err)
		}
		zeilen, hoechste = append(zeilen, x), max(hoechste, x.t)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("Echtzeit aus IRIS für den %s: %w", z.Datum, err)
	}
	e := z.fuegeIRIS(p, eq.Name, idx, zeilen)
	z.MerkeStand(eq.Name, hoechste)
	z.mu.Lock()
	z.irisJe.Zugeordnet += e.Zugeordnet
	z.irisJe.Mehrdeutig += e.Mehrdeutig
	z.irisJe.OhneFahrt += e.OhneFahrt
	z.mu.Unlock()
	return nil
}

// IRISZuordnung liefert, wie viele Meldungen aus IRIS eine Fahrt fanden.
func (z *Zeitleiste) IRISZuordnung() irisErgebnis {
	z.mu.Lock()
	defer z.mu.Unlock()
	return z.irisJe
}
