// Package werkzeuge enthält Auszug, Bericht und Wörterbuch-Training für den Rohspeicher.
package werkzeuge

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/oepnvnet/server/internal/einstellungen"
	"github.com/oepnvnet/server/internal/rohspeicher"
)

func dekompressor(e einstellungen.Rohspeicher) (*rohspeicher.Dekompressor, error) {
	w, err := rohspeicher.LadeWoerterbuecher(e.WoerterbuchPfad)
	if err != nil {
		return nil, err
	}
	d, err := rohspeicher.NeuerDekompressor(w)
	if err != nil {
		return nil, err
	}
	return d.MitAntwortFenster(e.AntwortFensterMiB), nil
}

func jeDatensatz(e einstellungen.Rohspeicher, quelle string, tag time.Time, f func(rohspeicher.Datensatz) bool) error {
	dek, err := dekompressor(e)
	if err != nil {
		return err
	}
	l, err := rohspeicher.OeffneSegment(rohspeicher.SegmentPfad(e.Pfad, quelle, tag), dek)
	if err != nil {
		return err
	}
	defer l.Schliesse()
	l.SetzeInhaltLesen(InhaltLesen(e))
	// nur Datensätze für Verweise merken, auf die später verwiesen wird: sonst hält der Leser die letzte
	// Antwort jedes Stroms (regional_gtfs: rund 1 GB, Abbruch mit Exit 137 im Container)
	if err := l.NurVerweisZiele(); err != nil {
		return err
	}
	for {
		d, err := l.Naechster()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if !f(d) {
			return nil
		}
	}
}

// Rohauszug schreibt den Inhalt der letzten Antwort eines Stroms bis zum Zeitpunkt bis (Nullzeit: ohne Grenze).
// Ohne strom listet er alle Ströme des Tages mit der Zahl ihrer Datensätze.
func Rohauszug(w io.Writer, e einstellungen.Rohspeicher, quelle string, tag time.Time, strom string, bis time.Time) error {
	if strom == "" {
		anzahl := map[string]int{}
		if err := jeDatensatz(e, quelle, tag, func(d rohspeicher.Datensatz) bool { anzahl[d.Strom]++; return true }); err != nil {
			return err
		}
		namen := make([]string, 0, len(anzahl))
		for n := range anzahl {
			namen = append(namen, n)
		}
		sort.Strings(namen)
		fmt.Fprintln(w, "Strom\tDatensätze")
		for _, n := range namen {
			fmt.Fprintf(w, "%s\t%d\n", n, anzahl[n])
		}
		return nil
	}
	var letzte []byte
	gefunden := false
	err := jeDatensatz(e, quelle, tag, func(d rohspeicher.Datensatz) bool {
		if !bis.IsZero() && d.Zeit.After(bis) {
			return false
		}
		if d.Strom == strom && d.Art == rohspeicher.ArtAntwort {
			letzte, gefunden = d.Inhalt, true
		}
		return true
	})
	if err != nil {
		return err
	}
	if !gefunden {
		return fmt.Errorf("Strom %q hat am %s in %s keine Antwort. Ohne -strom aufrufen, um alle Ströme zu sehen.", strom, tag.Format(time.DateOnly), quelle)
	}
	_, err = w.Write(letzte)
	return err
}

// Rohbericht schreibt je Quelle und Tag eine Zeile mit Datensätzen und Speicherbedarf (Markdown).
func Rohbericht(w io.Writer, e einstellungen.Rohspeicher, von, bis time.Time) error {
	eintraege, err := os.ReadDir(e.Pfad)
	if err != nil {
		return fmt.Errorf("rohspeicher.pfad %s lässt sich nicht lesen: %w", e.Pfad, err)
	}
	fmt.Fprintln(w, "| Quelle | Tag | Datensätze | Antworten | Unverändert | Fehler | Roh MB | Gespeichert MB | Faktor |")
	fmt.Fprintln(w, "|---|---|---|---|---|---|---|---|---|")
	for _, q := range eintraege {
		if !q.IsDir() {
			continue
		}
		for t := von.UTC().Truncate(24 * time.Hour); !t.After(bis); t = t.Add(24 * time.Hour) {
			pfad := rohspeicher.SegmentPfad(e.Pfad, q.Name(), t)
			info, err := os.Stat(pfad)
			if err != nil {
				continue
			}
			var gesamt, antworten, gleich, fehler int
			var roh int64
			err = jeDatensatz(e, q.Name(), t, func(d rohspeicher.Datensatz) bool {
				gesamt++
				switch d.Art {
				case rohspeicher.ArtAntwort:
					antworten++
					roh += int64(len(d.Inhalt))
				case rohspeicher.ArtUnveraendert:
					gleich++
				case rohspeicher.ArtFehler:
					fehler++
				}
				return true
			})
			if err != nil {
				fmt.Fprintf(w, "| %s | %s | Lesefehler: %v |||||||\n", q.Name(), t.Format(time.DateOnly), err)
				continue
			}
			faktor := 0.0
			if info.Size() > 0 {
				faktor = float64(roh) / float64(info.Size())
			}
			fmt.Fprintf(w, "| %s | %s | %d | %d | %d | %d | %.1f | %.1f | %.1f |\n", q.Name(), t.Format(time.DateOnly), gesamt, antworten, gleich, fehler,
				float64(roh)/(1<<20), float64(info.Size())/(1<<20), faktor)
		}
	}
	return nil
}

// TrainiereWoerterbuch trainiert aus den Datensätzen eines Tages ein Wörterbuch und macht es zum aktiven der Quelle.
func TrainiereWoerterbuch(e einstellungen.Rohspeicher, quelle string, tag time.Time, groesse, maxProben int) (string, uint32, error) {
	dek, err := dekompressor(e)
	if err != nil {
		return "", 0, err
	}
	l, err := rohspeicher.OeffneSegment(rohspeicher.SegmentPfad(e.Pfad, quelle, tag), dek)
	if err != nil {
		return "", 0, err
	}
	defer l.Schliesse()
	var proben [][]byte
	for len(proben) < maxProben {
		roh, err := l.NaechsterRoh()
		if errors.Is(err, io.EOF) || errors.Is(err, rohspeicher.ErrAbgeschnitten) {
			break
		}
		if err != nil {
			return "", 0, err
		}
		proben = append(proben, roh)
	}
	w, err := rohspeicher.TrainiereWoerterbuch(proben, groesse, e.ZstdStufe)
	if err != nil {
		return "", 0, err
	}
	id, err := rohspeicher.WoerterbuchID(w)
	if err != nil {
		return "", 0, err
	}
	if err := os.MkdirAll(e.WoerterbuchPfad, 0o755); err != nil {
		return "", 0, fmt.Errorf("rohspeicher.woerterbuch_pfad %s lässt sich nicht anlegen: %w", e.WoerterbuchPfad, err)
	}
	versioniert := filepath.Join(e.WoerterbuchPfad, fmt.Sprintf("%s-%d.dict", quelle, id))
	aktiv := filepath.Join(e.WoerterbuchPfad, quelle+".dict")
	for _, p := range []string{versioniert, aktiv} {
		if err := os.WriteFile(p, w, 0o644); err != nil {
			return "", 0, fmt.Errorf("Wörterbuch %s lässt sich nicht schreiben: %w", p, err)
		}
	}
	return aktiv, id, nil
}

// InhaltLesen übernimmt rohspeicher.inhalt_* für das Wiederherstellen umgewandelter ZIP-Antworten.
func InhaltLesen(e einstellungen.Rohspeicher) rohspeicher.InhaltLesen {
	return rohspeicher.InhaltLesen{ZipStufe: e.InhaltZipStufe, FensterMiB: e.InhaltFensterMiB, MaxKette: e.InhaltMaxKette}
}

// LegeInhaltAb legt die ZIP-Antworten des Segments eines Tages inhaltsgleich ab (rohspeicher.inhalt_*).
func LegeInhaltAb(e einstellungen.Rohspeicher, quelle string, tag time.Time, log *slog.Logger) (int64, int64, error) {
	if e.NachverdichtenStufe == 0 {
		return 0, 0, errors.New("Die inhaltsgleiche Ablage nutzt rohspeicher.nachverdichten_stufe; sie ist 0. Eine Stufe von 1 bis 22 eintragen.")
	}
	dek, err := dekompressor(e)
	if err != nil {
		return 0, 0, err
	}
	return rohspeicher.LegeInhaltAb(rohspeicher.InhaltOptionen{Wurzel: e.Pfad, Quelle: quelle, Tag: tag, Stufe: e.NachverdichtenStufe,
		VollstandTage: e.InhaltVollstandTage, Arbeit: e.InhaltArbeitPfad, Lesen: InhaltLesen(e), Dek: dek, Log: log})
}

// LegeInhaltAbBefehl ist der Befehl inhalt-ablegen: ein Segment umwandeln und das Ergebnis melden.
func LegeInhaltAbBefehl(w io.Writer, e einstellungen.Rohspeicher, quelle string, tag time.Time) error {
	beginn := time.Now()
	vorher, nachher, err := LegeInhaltAb(e, quelle, tag, slog.Default())
	if errors.Is(err, rohspeicher.ErrSchonAbgelegt) {
		fmt.Fprintf(w, "%s %s ist bereits inhaltsgleich abgelegt.\n", quelle, tag.Format(time.DateOnly))
		return nil
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "%s %s inhaltsgleich abgelegt und geprüft: %.1f MB → %.1f MB (%d s)\n", quelle, tag.Format(time.DateOnly),
		float64(vorher)/(1<<20), float64(nachher)/(1<<20), int(time.Since(beginn).Seconds()))
	return nil
}

// LegeAntwortenAb wandelt das Segment eines Tages in den Antwort-Abgleich um (rohspeicher.antwort_*).
func LegeAntwortenAb(ctx context.Context, e einstellungen.Rohspeicher, quelle string, tag time.Time) (int64, int64, error) {
	dek, err := dekompressor(e)
	if err != nil {
		return 0, 0, err
	}
	komp, err := rohspeicher.NeuerKompressor(max(e.NachverdichtenStufe, e.ZstdStufe), nil)
	if err != nil {
		return 0, 0, err
	}
	return rohspeicher.LegeAntwortenAb(ctx, rohspeicher.AntwortOptionen{Wurzel: e.Pfad, Quelle: quelle, Tag: tag, Programm: e.AntwortProgramm,
		Stufe: e.AntwortStufe, Arbeit: e.AntwortArbeitPfad, Dek: dek, Komp: komp})
}

// LegeAntwortenAbBefehl ist der Befehl antwort-ablegen: ein Segment umwandeln und das Ergebnis melden.
func LegeAntwortenAbBefehl(w io.Writer, e einstellungen.Rohspeicher, quelle string, tag time.Time) error {
	beginn := time.Now()
	vorher, nachher, err := LegeAntwortenAb(context.Background(), e, quelle, tag)
	if errors.Is(err, rohspeicher.ErrSchonAntwortAbgleich) {
		fmt.Fprintf(w, "%s %s liegt bereits im Antwort-Abgleich.\n", quelle, tag.Format(time.DateOnly))
		return nil
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "%s %s im Antwort-Abgleich abgelegt und geprüft: %.1f MB → %.1f MB (%d s)\n", quelle, tag.Format(time.DateOnly),
		float64(vorher)/(1<<20), float64(nachher)/(1<<20), int(time.Since(beginn).Seconds()))
	return nil
}

// Nachverdichte packt das Segment eines Tages mit rohspeicher.nachverdichten_stufe neu und
// meldet, wie viel Platz das gespart hat.
func Nachverdichte(w io.Writer, e einstellungen.Rohspeicher, quelle string, tag time.Time) error {
	n, err := VerdichteSegment(context.Background(), e, quelle, tag, false)
	if errors.Is(err, rohspeicher.ErrSchonVerdichtet) {
		fmt.Fprintf(w, "%s %s ist bereits nachverdichtet.\n", quelle, tag.Format(time.DateOnly))
		return nil
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "%s %s nachverdichtet: %.1f MB → %.1f MB\n", quelle, tag.Format(time.DateOnly), float64(n.Vorher)/(1<<20), float64(n.Nachher)/(1<<20))
	return nil
}

// Nachverdichtung ist das Ergebnis von VerdichteSegment.
type Nachverdichtung struct {
	Vorher, Nachher int64   // Bytes des Segments
	Probe           float64 // Anteil, den die Probe sparte (0 bis 1; ohne Probe 0)
	Belassen        bool    // die Probe sparte weniger als rohspeicher.nachverdichten_mindestens_prozent: Segment wie aufgezeichnet
}

// VerdichteSegment packt das Segment eines Tages mit der Nachverdichtungsstufe und dem aktiven Wörterbuch der Quelle
// neu. Mit probe packt es erst eine Probe (rohspeicher.nachverdichten_probe_mib); spart sie weniger als
// rohspeicher.nachverdichten_mindestens_prozent, bleibt das Segment, wie es aufgezeichnet wurde, und gilt als erledigt.
func VerdichteSegment(ctx context.Context, e einstellungen.Rohspeicher, quelle string, tag time.Time, probe bool) (Nachverdichtung, error) {
	if e.NachverdichtenStufe == 0 {
		return Nachverdichtung{}, errors.New("Nachverdichten ist abgeschaltet (rohspeicher.nachverdichten_stufe = 0).")
	}
	dek, err := dekompressor(e)
	if err != nil {
		return Nachverdichtung{}, err
	}
	wb, err := rohspeicher.LadeAktivesWoerterbuch(e.WoerterbuchPfad, quelle)
	if err != nil {
		return Nachverdichtung{}, err
	}
	komp, err := rohspeicher.NeuerKompressor(e.NachverdichtenStufe, wb)
	if err != nil {
		return Nachverdichtung{}, err
	}
	pfad := rohspeicher.SegmentPfad(e.Pfad, quelle, tag)
	var n Nachverdichtung
	if probe && e.NachverdichtenMindestensProzent > 0 {
		if n.Probe, err = rohspeicher.SchaetzeErsparnis(ctx, pfad, dek, komp, int64(e.NachverdichtenProbeMiB)<<20); err != nil {
			return n, err
		}
		if n.Probe*100 < float64(e.NachverdichtenMindestensProzent) {
			info, err := os.Stat(pfad)
			if err != nil {
				return n, err
			}
			n.Vorher, n.Nachher, n.Belassen = info.Size(), info.Size(), true
			return n, rohspeicher.BelasseSegment(pfad)
		}
	}
	n.Vorher, n.Nachher, err = rohspeicher.Verdichte(ctx, pfad, dek, komp)
	return n, err
}
