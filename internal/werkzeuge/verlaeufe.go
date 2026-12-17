package werkzeuge

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"time"

	"github.com/oepnvnet/server/internal/einstellungen"
	"github.com/oepnvnet/server/internal/rohspeicher"
	"github.com/oepnvnet/server/internal/verarbeitung"
)

// Schreiber nimmt Zeilen für eine Tabelle auf (datenbank.ClickHouse.Schreibe).
type Schreiber interface {
	Schreibe(ctx context.Context, tabelle string, zeilen [][]any) error
}

// buendelSchreiber sammelt Zeilen je Tabelle und schreibt sie in Bündeln von max Zeilen.
type buendelSchreiber struct {
	ctx    context.Context
	ziel   Schreiber
	max    int
	zeilen map[string][][]any
	anzahl map[string]int
}

func (b *buendelSchreiber) Fuege(tabelle string, werte ...any) error {
	b.zeilen[tabelle] = append(b.zeilen[tabelle], werte)
	b.anzahl[tabelle]++
	if len(b.zeilen[tabelle]) >= b.max {
		return b.leere(tabelle)
	}
	return nil
}

func (b *buendelSchreiber) leere(tabelle string) error {
	z := b.zeilen[tabelle]
	b.zeilen[tabelle] = nil
	if err := b.ziel.Schreibe(b.ctx, tabelle, z); err != nil {
		return fmt.Errorf("Schreiben nach %s: %w", tabelle, err)
	}
	return nil
}

// VerlaeufeNachtragen liest den letzten Fahrplan (GTFS-Zip) der Quelle am Tag aus dem Rohspeicher und schreibt seine
// Verläufe (shapes.txt) nach gtfs_fahrtverlauf und gtfs_verlaufpunkt, unter derselben Version wie der Verarbeiter.
// Für Fahrpläne, die vor dem Einschalten von verlaeufe verarbeitet wurden.
func VerlaeufeNachtragen(ctx context.Context, w io.Writer, e einstellungen.Einstellungen, ziel Schreiber, quelle string, tag time.Time) error {
	var inhalt []byte
	if err := jeDatensatz(e.Rohspeicher, quelle, tag, func(d rohspeicher.Datensatz) bool {
		if d.Art == rohspeicher.ArtAntwort && len(d.Inhalt) > 0 {
			inhalt = d.Inhalt
		}
		return true
	}); err != nil {
		return err
	}
	if inhalt == nil {
		return fmt.Errorf("%s hat am %s keinen Fahrplan im Rohspeicher. Den Tag nehmen, an dem der Fahrplan neu kam (rohbericht zeigt die Tage mit Antworten).", quelle, tag.Format(time.DateOnly))
	}
	r, err := zip.NewReader(bytes.NewReader(inhalt), int64(len(inhalt)))
	if err != nil {
		return fmt.Errorf("Der Fahrplan von %s am %s ist kein lesbares Zip: %w", quelle, tag.Format(time.DateOnly), err)
	}
	version := verarbeitung.GTFSVersion(inhalt)
	b := &buendelSchreiber{ctx: ctx, ziel: ziel, max: max(1, e.Verarbeiter.Buendelgroesse), zeilen: map[string][][]any{}, anzahl: map[string]int{}}
	start := time.Now()
	if err := verarbeitung.Verlaeufe(r, quelle, version, b); err != nil {
		return err
	}
	for t := range b.zeilen {
		if err := b.leere(t); err != nil {
			return err
		}
	}
	fmt.Fprintf(w, "%s Version %s: %d Fahrten mit Verlauf, %d Punkte geschrieben (%s)\n", quelle, version,
		b.anzahl["gtfs_fahrtverlauf"], b.anzahl["gtfs_verlaufpunkt"], time.Since(start).Round(time.Second))
	return nil
}
