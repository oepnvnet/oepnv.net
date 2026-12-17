package rekonstruktion

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/oepnvnet/server/internal/einstellungen"
)

// Zuordnungsprobe lädt Fahrplan und Echtzeit eines Betriebstags wie die Auskunft und schreibt je
// Quelle, wie viele Fahrten Echtzeit bekamen, wie viele fremde Fahrten zugeordnet wurden und wie viele
// Angaben einer Quelle mit höherem Rang wichen. Sie schreibt nichts in die Datenbank.
func Zuordnungsprobe(ctx context.Context, q Quelle, e einstellungen.Auskunft, tag time.Time, aus io.Writer) error {
	plan, err := NeuerEchtzeitplan(e)
	if err != nil {
		return err
	}
	zone, err := time.LoadLocation(e.Zeitzone)
	if err != nil {
		return err
	}
	start := time.Now()
	v, err := q.NeuesteVersion(ctx, e.FahrplanQuelle)
	if err != nil {
		return err
	}
	p, err := q.LadeFahrplan(ctx, e.FahrplanQuelle, v, zone)
	if err != nil {
		return err
	}
	fmt.Fprintf(aus, "Fahrplan %s %s: %d Fahrten, %d Halte (%.0f s)\n", e.FahrplanQuelle, v, len(p.Fahrten), len(p.Halte), time.Since(start).Seconds())
	start = time.Now()
	z := NeueZeitleiste(DatumAus(tag))
	if err := q.LadeEchtzeit(ctx, p, z, plan); err != nil {
		return err
	}
	zeilen, unpassend := z.Umfang()
	fmt.Fprintf(aus, "Echtzeit %s: %d Änderungen, %d ohne passenden Halt (%.0f s)\n\n", z.Datum, zeilen, unpassend, time.Since(start).Seconds())

	jeQuelle := z.FahrtenJeQuelle()
	verdraengt, zuordnung, ohneHalt := z.Verdraengt(), z.Zuordnung(), z.OhneHalt()
	fmt.Fprintln(aus, "| Rang | Quelle | Art | Fahrten mit Echtzeit | gewichene Angaben | Angaben ohne Halt | fremde Fahrten | zugeordnet | mehrdeutig | ohne Treffer | ohne Halte | wartende Zeilen | abgelegt | verworfen |")
	fmt.Fprintln(aus, "|---|---|---|---|---|---|---|---|---|---|---|---|---|---|")
	for i, eq := range plan.Quellen {
		art := "direkt"
		zu := zuordnung[eq.Name]
		if !eq.Direkt {
			art = "Zuordnung"
		}
		fmt.Fprintf(aus, "| %d | %s | %s | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d |\n", i+1, eq.Name, art, jeQuelle[eq.Name], verdraengt[eq.Name], ohneHalt[eq.Name],
			zu.Fahrten, zu.Zugeordnet, zu.Mehrdeutig, zu.OhneTreffer, zu.OhneHalte, zu.OffeneZeilen, zu.Abgelegt, zu.Verworfen)
	}
	fmt.Fprintf(aus, "\nFahrten mit Echtzeit gesamt: %d von %d aktiven\n", len(z.quelleVon), len(p.Aktiv(z.Datum)))
	return nil
}
