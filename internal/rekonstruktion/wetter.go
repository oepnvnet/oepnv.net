package rekonstruktion

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/oepnvnet/server/internal/datenbank"
)

// Warnung ist eine Meldung des DWD (CAP) aus dwd_warnung.
type Warnung struct {
	Kennung      string
	Gesendet     time.Time
	Art          string // Alert, Update, Cancel
	Bezuege      []string
	Ereignis     string
	Schwere      string // Minor, Moderate, Severe, Extreme
	Beginn, Ende *time.Time
	Warnzellen   []uint64
}

// WetterQuelle liefert Warnungen, die in einem Zeitraum gesendet wurden (ClickHouse oder eine Fälschung in Tests).
type WetterQuelle interface {
	Wetterwarnungen(ctx context.Context, quellen, dringlichkeit []string, von, bis time.Time) ([]Warnung, error)
}

// schwereStufe ordnet die CAP-Schwere: je höher, desto ernster.
var schwereStufe = map[string]uint8{"Minor": 1, "Moderate": 2, "Severe": 3, "Extreme": 4}

// gemeindeZelle ist der Anfang der Warnzellen auf Gemeindeebene: 8 und der achtstellige Gemeindeschlüssel (DWD).
const gemeindeZelle = 800_000_000

type wetterAbschnitt struct {
	von, bis int64 // Unix-Sekunden, bis ausgeschlossen
	stufe    uint8
	schwere  string
	ereignis string
}

// Wetterlage nennt je Warnzelle die gültigen Abschnitte der Warnungen.
type Wetterlage struct {
	zellen map[uint64][]wetterAbschnitt
}

// NeueWetterlage baut die Abschnitte: eine Warnung gilt von Beginn bis Ende; eine spätere Meldung, die sich
// auf sie bezieht (Update oder Cancel), beendet sie mit ihrem Sendezeitpunkt. Cancel selbst warnt nicht.
func NeueWetterlage(ws []Warnung) *Wetterlage {
	ersetzt := map[string]int64{}
	for _, w := range ws {
		for _, b := range w.Bezuege {
			if t, ok := ersetzt[b]; !ok || w.Gesendet.Unix() < t {
				ersetzt[b] = w.Gesendet.Unix()
			}
		}
	}
	l := &Wetterlage{zellen: map[uint64][]wetterAbschnitt{}}
	for _, w := range ws {
		stufe, ok := schwereStufe[w.Schwere]
		if w.Art == "Cancel" || !ok {
			continue
		}
		a := wetterAbschnitt{von: w.Gesendet.Unix(), bis: math.MaxInt64, stufe: stufe, schwere: w.Schwere, ereignis: w.Ereignis}
		if w.Beginn != nil {
			a.von = w.Beginn.Unix()
		}
		if w.Ende != nil {
			a.bis = w.Ende.Unix()
		}
		if t, ok := ersetzt[w.Kennung]; ok && t < a.bis {
			a.bis = t
		}
		if a.bis <= a.von {
			continue
		}
		for _, z := range w.Warnzellen {
			if z >= gemeindeZelle && z < 2*gemeindeZelle {
				l.zellen[z] = append(l.zellen[z], a)
			}
		}
	}
	return l
}

// vor meldet, ob a bei einer Gemeinde vor b steht: höhere Schwere, bei gleicher Schwere der frühere Beginn, dann
// das Ereignis im Alphabet. So hängt die Wahl nicht von der Reihenfolge ab, in der ClickHouse die Zeilen liefert.
func (a *wetterAbschnitt) vor(b *wetterAbschnitt) bool {
	if a.stufe != b.stufe {
		return a.stufe > b.stufe
	}
	if a.von != b.von {
		return a.von < b.von
	}
	return a.ereignis < b.ereignis
}

// Bei liefert für eine Gemeinde (achtstelliger Schlüssel) zum Zeitpunkt t die ernsteste Warnung: Schwere und
// Ereignis, „keine“ ohne Warnung. Bei gleicher Schwere gilt die Warnung, die früher begann, dann das Ereignis im
// Alphabet. Ohne Gemeindeschlüssel oder ohne Wetterlage bleibt beides leer.
func (l *Wetterlage) Bei(ags string, t int64) (schwere, ereignis string) {
	if l == nil || len(ags) != 8 {
		return "", ""
	}
	n, err := strconv.ParseUint(ags, 10, 64)
	if err != nil {
		return "", ""
	}
	var best *wetterAbschnitt
	for i, a := range l.zellen[gemeindeZelle+n] {
		if t >= a.von && t < a.bis && (best == nil || a.vor(best)) {
			best = &l.zellen[gemeindeZelle+n][i]
		}
	}
	if best == nil {
		return "keine", ""
	}
	return best.schwere, best.ereignis
}

var abfrageWetterwarnungen = datenbank.Benenne("wetterwarnungen")

// Wetterwarnungen liest die Meldungen aus dwd_warnung, die zwischen von und bis gesendet wurden.
func (q CHQuelle) Wetterwarnungen(ctx context.Context, quellen, dringlichkeit []string, von, bis time.Time) ([]Warnung, error) {
	rows, err := q.CH.Zeilen(ctx, abfrageWetterwarnungen, `SELECT kennung, gesendet, art, bezuege, ereignis, schwere, beginn, ende, warnzellen
		FROM dwd_warnung FINAL
		WHERE quelle IN (@quellen) AND status = 'Actual' AND dringlichkeit IN (@dringlichkeit) AND gesendet BETWEEN @von AND @bis`,
		clickhouse.Named("quellen", quellen), clickhouse.Named("dringlichkeit", dringlichkeit),
		clickhouse.Named("von", von.UTC()), clickhouse.Named("bis", bis.UTC()))
	if err != nil {
		return nil, fmt.Errorf("Wetterwarnungen lassen sich nicht lesen: %w", err)
	}
	defer rows.Close()
	var aus []Warnung
	for rows.Next() {
		var w Warnung
		if err := rows.Scan(&w.Kennung, &w.Gesendet, &w.Art, &w.Bezuege, &w.Ereignis, &w.Schwere, &w.Beginn, &w.Ende, &w.Warnzellen); err != nil {
			return nil, err
		}
		aus = append(aus, w)
	}
	return aus, rows.Err()
}
