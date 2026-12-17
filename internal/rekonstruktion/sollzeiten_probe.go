package rekonstruktion

import (
	"context"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/oepnvnet/server/internal/einstellungen"
)

// Sollzeitenprobe zeigt für eine Fahrt ohne Sollzeiten, welche Ersatzfahrten aus auskunft.sollzeiten_ersatz
// in Frage kommen und woran die Übernahme scheitert. Sie schreibt nichts in die Datenbank.
func Sollzeitenprobe(ctx context.Context, q Quelle, e einstellungen.Auskunft, fahrtID string, aus io.Writer) error {
	sq, ok := q.(sollQuelle)
	if !ok {
		return fmt.Errorf("Die Quelle liefert keine Sollfahrten.")
	}
	plan, err := NeuerEchtzeitplan(e)
	if err != nil {
		return err
	}
	zone, err := time.LoadLocation(e.Zeitzone)
	if err != nil {
		return err
	}
	v, err := q.NeuesteVersion(ctx, e.FahrplanQuelle)
	if err != nil {
		return err
	}
	p, err := q.LadeFahrplan(ctx, e.FahrplanQuelle, v, zone)
	if err != nil {
		return err
	}
	p.MarkiereOhneSollzeiten(e.SollzeitenMindesthalte)
	f := int32(-1)
	for i := range p.Fahrten {
		if p.Fahrten[i].ID == fahrtID {
			f = int32(i)
		}
	}
	if f < 0 {
		return fmt.Errorf("Die Fahrt %q steht nicht im Fahrplan %s %s.", fahrtID, e.FahrplanQuelle, v)
	}
	a, ende := p.Positionen(f)
	name := p.Linien[p.Fahrten[f].Linie].Name
	h0 := p.Halte[p.HaltIdx[a]]
	fmt.Fprintf(aus, "Fahrt %s, Linie %q, %d Halte, ohne Sollzeiten: %v, erste Abfahrt %d s (%s), erster Halt %s %q (Index %d)\n",
		fahrtID, name, ende-a, p.Fahrten[f].OhneSollzeiten, p.Ab[a], time.Unix(int64(p.Ab[a]), 0).UTC().Format("15:04"), h0.ID, h0.Name, p.HaltIdx[a])
	toleranz := int32(e.SollzeitenToleranz.D().Seconds())
	for _, quelle := range e.SollzeitenErsatz {
		ersatz, err := sq.SollFahrten(ctx, quelle, []string{name}, func(ff *FremdeFahrt) bool {
			ab := erstesAb(ff)
			return ab != ohneZeit && abs64(int64(ab-p.Ab[a])) <= int64(toleranz)+60
		})
		if err != nil {
			return err
		}
		fmt.Fprintf(aus, "\n%s: %d Ersatzfahrten mit Linie %q um diese Zeit\n", quelle, len(ersatz), name)
		for _, ff := range ersatz {
			hs, err := sq.FremdeHalte(ctx, quelle, []string{ff.Halte[0].StopID}, time.Time{})
			if err != nil {
				return err
			}
			var abgebildet []int32
			if len(hs) > 0 {
				abgebildet = p.bildeHalt(hs[0], plan.Regeln)
			}
			halt := map[string][]int32{}
			ids := []string{}
			for _, h := range ff.Halte {
				ids = append(ids, h.StopID)
			}
			alle, _ := sq.FremdeHalte(ctx, quelle, ids, time.Time{})
			for _, h := range alle {
				halt[h.ID] = p.bildeHalt(h, plan.Regeln)
			}
			gefunden := 0
			for _, h := range ff.Halte {
				if len(halt[h.StopID]) > 0 {
					gefunden++
				}
			}
			fmt.Fprintf(aus, "- erste Abfahrt %d s, %d Halte (%d abgebildet), erster Halt %s %v → %v, enthält Index %d: %v\n",
				erstesAb(ff), len(ff.Halte), gefunden, ff.Halte[0].StopID, hs, abgebildet, p.HaltIdx[a], slices.Contains(abgebildet, p.HaltIdx[a]))
			if p.Fahrten[f].OhneSollzeiten {
				for k := a; k < ende; k++ {
					drin := false
					for _, h := range ff.Halte {
						if slices.Contains(halt[h.StopID], p.HaltIdx[k]) {
							drin = true
						}
					}
					if !drin {
						x := p.Halte[p.HaltIdx[k]]
						fmt.Fprintf(aus, "  ohne Gegenstück: Position %d, %s %q %.6f/%.6f, Station %d\n", k-a, x.ID, x.Name, x.Lat, x.Lon, x.Station)
					}
				}
				ok, grund := uebertrage(p, f, ff, halt, e.SollzeitenAnteil)
				fmt.Fprintf(aus, "  Übernahme: %v %s\n", ok, grund)
			}
		}
	}
	return nil
}
