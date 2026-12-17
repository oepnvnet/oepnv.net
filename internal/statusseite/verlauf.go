package statusseite

import (
	"sort"
	"sync"
	"time"
)

// Schritt ist der Abstand der Proben im Verlauf. Prometheus liest alle 15 s; fünf Minuten reichen für Tage und
// Störungen und halten 90 Tage bei rund 26 000 Proben je Teil.
const Schritt = 5 * time.Minute

// Verlauf hält die Befunde je Zeitpunkt (Vielfache von Schritt) für die letzten Tage.
type Verlauf struct {
	mu     sync.RWMutex
	proben map[int64][anzahlTeile]Befund
}

func NeuerVerlauf() *Verlauf { return &Verlauf{proben: map[int64][anzahlTeile]Befund{}} }

// Setze speichert die Befunde zu einem Zeitpunkt und vergisst alles vor vergessen.
func (v *Verlauf) Setze(befunde map[int64][anzahlTeile]Befund, vergessen int64) {
	v.mu.Lock()
	defer v.mu.Unlock()
	for t, b := range befunde {
		v.proben[t] = b
	}
	for t := range v.proben {
		if t < vergessen {
			delete(v.proben, t)
		}
	}
}

// Anzahl der Proben, für die Prüfung des ersten Ladens.
func (v *Verlauf) Anzahl() int {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return len(v.proben)
}

type probe struct {
	zeit int64
	b    [anzahlTeile]Befund
}

func (v *Verlauf) sortiert() []probe {
	v.mu.RLock()
	defer v.mu.RUnlock()
	ps := make([]probe, 0, len(v.proben))
	for t, b := range v.proben {
		ps = append(ps, probe{t, b})
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].zeit < ps[j].zeit })
	return ps
}

// Tag eines Teils: wie viele Minuten gemessen, gestört (ein Teil der Quellen) und ausgefallen.
type Tag struct {
	Tag        string   `json:"tag"` // JJJJ-MM-TT in Europe/Berlin
	Gemessen   int      `json:"gemessen_min,omitempty"`
	Gestoert   int      `json:"gestoert_min,omitempty"`
	Ausfall    int      `json:"ausfall_min,omitempty"`
	Stufe      string   `json:"stufe,omitempty"`      // gut, zaeh, schlecht; leer ohne Messung
	Verfuegbar *float64 `json:"verfuegbar,omitempty"` // Anteil der gemessenen Zeit ohne Störung, 0 bis 1
}

// stufe eines Tages: ein Ausfall ab 15 Minuten ist schlecht, jede andere Störung zäh.
func (t *Tag) stufe() {
	if t.Gemessen == 0 {
		return
	}
	switch {
	case t.Ausfall >= 15:
		t.Stufe = "schlecht"
	case t.Gestoert+t.Ausfall > 0:
		t.Stufe = "zaeh"
	default:
		t.Stufe = "gut"
	}
	v := 1 - float64(t.Gestoert+t.Ausfall)/float64(t.Gemessen)
	t.Verfuegbar = &v
}

// Tage liefert für jeden Teil die letzten anzahl Tage bis einschließlich heute, ältester zuerst.
func (v *Verlauf) Tage(jetzt time.Time, ort *time.Location, anzahl int) [anzahlTeile][]Tag {
	heute := jetzt.In(ort)
	erster := time.Date(heute.Year(), heute.Month(), heute.Day()-anzahl+1, 0, 0, 0, 0, ort)
	var tage [anzahlTeile][]Tag
	index := map[string]int{}
	for i := range anzahl {
		d := time.Date(erster.Year(), erster.Month(), erster.Day()+i, 0, 0, 0, 0, ort).Format(time.DateOnly)
		index[d] = i
		for teil := range anzahlTeile {
			tage[teil] = append(tage[teil], Tag{Tag: d})
		}
	}
	minuten := int(Schritt / time.Minute)
	for _, p := range v.sortiert() {
		i, ok := index[time.Unix(p.zeit, 0).In(ort).Format(time.DateOnly)]
		if !ok {
			continue
		}
		for teil := range anzahlTeile {
			t := &tage[teil][i]
			switch p.b[teil].Zustand {
			case Unbekannt:
				continue
			case Gestoert:
				t.Gestoert += minuten
			case Ausfall:
				t.Ausfall += minuten
			}
			t.Gemessen += minuten
		}
	}
	for teil := range anzahlTeile {
		for i := range tage[teil] {
			tage[teil][i].stufe()
		}
	}
	return tage
}

// Vorfall ist eine zusammenhängende Störung eines Teils.
type Vorfall struct {
	Teil      int
	Beginn    int64
	Ende      int64 // 0: dauert an
	Ausfall   bool  // mindestens eine Probe mit Ausfall des ganzen Teils
	Betroffen []string
}

// Vorfaelle leitet die Störungen aus dem Verlauf ab, jüngste zuerst. Proben ohne Messwerte unterbrechen eine
// Störung nicht; sie endet mit der ersten Probe, in der der Teil wieder gut ist. Eine Störung, die bis zur jüngsten
// Probe reicht, dauert an.
func (v *Verlauf) Vorfaelle() []Vorfall {
	ps := v.sortiert()
	var alle []Vorfall
	for teil := range anzahlTeile {
		var offen *Vorfall
		betroffen := map[string]bool{}
		schliesse := func(ende int64) {
			for q := range betroffen {
				offen.Betroffen = append(offen.Betroffen, q)
			}
			sort.Strings(offen.Betroffen)
			offen.Ende = ende
			alle = append(alle, *offen)
			offen = nil
			betroffen = map[string]bool{}
		}
		for _, p := range ps {
			b := p.b[teil]
			switch b.Zustand {
			case Gut:
				if offen != nil {
					schliesse(p.zeit)
				}
			case Gestoert, Ausfall:
				if offen == nil {
					offen = &Vorfall{Teil: teil, Beginn: p.zeit}
				}
				if b.Zustand == Ausfall {
					offen.Ausfall = true
				}
				for _, q := range b.Betroffen {
					betroffen[q] = true
				}
			}
		}
		if offen != nil {
			schliesse(0)
		}
	}
	sort.SliceStable(alle, func(i, j int) bool { return alle[i].Beginn > alle[j].Beginn })
	return alle
}

// Beginn liefert die Zeit der ältesten Probe (0 ohne Proben).
func (v *Verlauf) Beginn() int64 {
	v.mu.RLock()
	defer v.mu.RUnlock()
	var b int64
	for t := range v.proben {
		if b == 0 || t < b {
			b = t
		}
	}
	return b
}
