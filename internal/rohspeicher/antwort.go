package rohspeicher

// Antwort-Abgleich (seit 09.10.2026, Entscheidung des Maintainers): große Echtzeit-Antworten (GTFS-RT von DELFI, VBB,
// VBN) ändern sich von Abruf zu Abruf nur in wenigen Bytes je Fahrt. Die Ablage nach Teilstücken speichert eine
// geänderte Fahrt dagegen ganz. Nachts legt der Sammler solche Segmente deshalb neu ab: jede Antwort als
// zstd-Unterschied zur vorigen Antwort desselben Stroms (--patch-from, gemessen DELFI −77 % bei Stufe 9).
//
// Rahmeninhalt im Segment mit Kopf FSRA0001, erstes Byte die Form:
//   0  gewöhnlicher Datensatz ohne Verweise, mit dem Kompressor gepackt (Betrieb, unverändert, Fehler)
//   1  Antwort: Länge und Kopf des Datensatzes (kodiert, ohne Teile, ungepackt), danach der Inhalt als zstd-Rahmen,
//      gepackt gegen den Inhalt der vorigen Antwort desselben Stroms im Segment (die erste ohne Bezug)
//
// Packen braucht das zstd-Programm (rohspeicher.antwort_programm): die Go-Bibliothek findet Übereinstimmungen
// im fernen Bezug kaum (gemessen −42 % statt −77 %). Lesen braucht nur die Bibliothek. Der Kopf bleibt ungepackt,
// damit Leser mit NurKopf ohne die Kette der Inhalte auskommen.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/klauspost/compress/zstd"
)

const (
	formGewoehnlich byte = 0
	formAntwort     byte = 1
)

// ErrSchonAntwortAbgleich meldet ein Segment, das schon im Antwort-Abgleich liegt.
var ErrSchonAntwortAbgleich = errors.New("Segment liegt bereits im Antwort-Abgleich")

// AntwortOptionen beschreibt das Umwandeln eines Segments in den Antwort-Abgleich.
type AntwortOptionen struct {
	Wurzel, Quelle string
	Tag            time.Time
	Programm       string        // zstd-Programm (rohspeicher.antwort_programm)
	Stufe          int           // zstd-Stufe des Unterschieds (rohspeicher.antwort_stufe)
	Arbeit         string        // Verzeichnis für den Bezug und die aktuelle Antwort (rohspeicher.antwort_arbeit_pfad)
	Dek            *Dekompressor // mit MitAntwortFenster (rohspeicher.antwort_fenster_mib)
	Komp           *Kompressor   // für gewöhnliche Datensätze (rohspeicher.nachverdichten_stufe)
	Log            *slog.Logger
}

// LegeAntwortenAb wandelt ein abgeschlossenes Segment in den Antwort-Abgleich um. Das Ergebnis entsteht in
// <pfad>.neu, wird Datensatz für Datensatz gegen das Original geprüft (Zeit, Strom, Art, Status, Meta, Inhalt)
// und ersetzt es erst danach. Bei jedem Fehler bleibt das Original unverändert.
func LegeAntwortenAb(ctx context.Context, o AntwortOptionen) (vorher, nachher int64, err error) {
	pfad := SegmentPfad(o.Wurzel, o.Quelle, o.Tag)
	switch art, err := kopfArtVon(pfad); {
	case err != nil:
		return 0, 0, err
	case art == kopfAntwort:
		return 0, 0, ErrSchonAntwortAbgleich
	case art == kopfInhalt:
		return 0, 0, errors.New("Segment ist inhaltsgleich abgelegt (ZIP-Quelle); der Antwort-Abgleich gilt nur für Quellen ohne inhalt_abgleich")
	}
	arbeit := filepath.Join(o.Arbeit, o.Quelle+"-"+o.Tag.UTC().Format(time.DateOnly))
	os.RemoveAll(arbeit)
	if err := os.MkdirAll(arbeit, 0o755); err != nil {
		return 0, 0, fmt.Errorf("Arbeitsverzeichnis %s lässt sich nicht anlegen: %w. rohspeicher.antwort_arbeit_pfad prüfen.", arbeit, err)
	}
	defer os.RemoveAll(arbeit)

	l, err := OeffneSegment(pfad, o.Dek)
	if err != nil {
		return 0, 0, err
	}
	defer l.Schliesse()
	neuPfad := pfad + ".neu"
	ziel, err := os.OpenFile(neuPfad, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return 0, 0, fmt.Errorf("Zwischendatei %s lässt sich nicht anlegen: %w. Freien Platz und Rechte prüfen.", neuPfad, err)
	}
	abbruch := func(e error) (int64, int64, error) {
		ziel.Close()
		os.Remove(neuPfad)
		return 0, 0, fmt.Errorf("Antwort-Abgleich von %s abgebrochen, das Segment bleibt unverändert: %w", pfad, e)
	}
	if _, err := ziel.Write(antwortKopf); err != nil {
		return abbruch(err)
	}
	bezug := map[string]string{} // Strom -> Datei mit dem Inhalt der vorigen Antwort
	for nr := 0; ; nr++ {
		if ctx.Err() != nil {
			return abbruch(ctx.Err())
		}
		d, err := l.Naechster()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return abbruch(err)
		}
		if d.Art != ArtAntwort {
			var teile [][]byte
			if len(d.Inhalt) > 0 {
				teile = [][]byte{d.Inhalt}
			}
			_, err = schreibeRahmenStrom(ziel, &Kompressor{}, func(w io.Writer) error {
				var b bytes.Buffer
				if _, _, _, err := kodiereNach(&b, d, teile, nil); err != nil {
					return err
				}
				_, err := w.Write(append([]byte{formGewoehnlich}, o.Komp.Packe(b.Bytes())...))
				return err
			})
			if err != nil {
				return abbruch(err)
			}
			continue
		}
		var kopf bytes.Buffer
		if _, _, _, err := kodiereNach(&kopf, d, nil, nil); err != nil {
			return abbruch(err)
		}
		aktuell := filepath.Join(arbeit, strconv.Itoa(nr))
		if err := os.WriteFile(aktuell, d.Inhalt, 0o644); err != nil {
			return abbruch(fmt.Errorf("Zwischendatei %s: %w. rohspeicher.antwort_arbeit_pfad braucht Platz für zwei Antworten je Strom.", aktuell, err))
		}
		gepackt, err := packeGegen(ctx, o.Programm, o.Stufe, bezug[d.Strom], aktuell)
		if err != nil {
			return abbruch(err)
		}
		if alt := bezug[d.Strom]; alt != "" {
			os.Remove(alt)
		}
		bezug[d.Strom] = aktuell
		_, err = schreibeRahmenStrom(ziel, &Kompressor{}, func(w io.Writer) error {
			b := append([]byte{formAntwort}, appendBytes(nil, kopf.Bytes())...)
			if _, err := w.Write(b); err != nil {
				return err
			}
			_, err := w.Write(gepackt)
			return err
		})
		if err != nil {
			return abbruch(err)
		}
	}
	if err := ziel.Sync(); err != nil {
		return abbruch(err)
	}
	if err := vergleicheInhalte(pfad, neuPfad, o.Dek); err != nil {
		return abbruch(fmt.Errorf("Prüfung fehlgeschlagen: %w", err))
	}
	infoAlt, err := os.Stat(pfad)
	if err != nil {
		return abbruch(err)
	}
	infoNeu, err := ziel.Stat()
	if err != nil {
		return abbruch(err)
	}
	ziel.Close()
	l.Schliesse()
	if err := os.Rename(neuPfad, pfad); err != nil {
		os.Remove(neuPfad)
		return 0, 0, fmt.Errorf("Segment im Antwort-Abgleich lässt sich nicht an die Stelle von %s setzen: %w. Das Original bleibt unverändert.", pfad, err)
	}
	return infoAlt.Size(), infoNeu.Size(), nil
}

// packeGegen packt die Datei aktuell mit dem zstd-Programm, gegen die Datei bezug (leer: ohne Bezug).
func packeGegen(ctx context.Context, programm string, stufe int, bezug, aktuell string) ([]byte, error) {
	args := []string{"-q", "-c", "-" + strconv.Itoa(stufe)}
	if stufe > 19 {
		args = append([]string{"--ultra"}, args...)
	}
	// mit Bezug nur, wenn beide Dateien Inhalt haben: zstd 1.5.7 bricht mit --patch-from bei einer leeren Datei ab
	// (FIO_highbit64: Assertion `v != 0', #18). Ohne Bezug gepackt liest entpackeGegen dasselbe, auch mit Bezug.
	if bezug != "" && nichtLeer(bezug) && nichtLeer(aktuell) {
		args = append(args, "--patch-from="+bezug)
	}
	var aus, fehler bytes.Buffer
	cmd := exec.CommandContext(ctx, programm, append(args, aktuell)...)
	cmd.Stdout, cmd.Stderr = &aus, &fehler
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("zstd-Programm %s scheitert: %w %s. rohspeicher.antwort_programm prüfen.", programm, err, bytes.TrimSpace(fehler.Bytes()))
	}
	return aus.Bytes(), nil
}

// nichtLeer meldet, ob die Datei Inhalt hat (eine fehlende gilt als nicht leer, zstd meldet den Fehler).
func nichtLeer(pfad string) bool {
	info, err := os.Stat(pfad)
	return err != nil || info.Size() > 0
}

// entpackeGegen liest einen zstd-Rahmen, der gegen bezug (leer: ohne Bezug) gepackt ist. fensterMiB begrenzt
// Fenster und Speicher (0: Grenzen der Bibliothek).
func entpackeGegen(rahmen, bezug []byte, fensterMiB int) ([]byte, error) {
	opts := []zstd.DOption{zstd.WithDecoderConcurrency(1)}
	if fensterMiB > 0 {
		opts = append(opts, zstd.WithDecoderMaxWindow(uint64(fensterMiB)<<20), zstd.WithDecoderMaxMemory(uint64(fensterMiB)<<21))
	}
	if len(bezug) > 0 {
		opts = append(opts, zstd.WithDecoderDictRaw(0, bezug))
	}
	dec, err := zstd.NewReader(nil, opts...)
	if err != nil {
		return nil, err
	}
	defer dec.Close()
	return dec.DecodeAll(rahmen, nil)
}

// vergleicheInhalte prüft, ob zwei Segmente dieselben Datensätze mit demselben Inhalt in derselben Reihenfolge
// enthalten. Anders als vergleiche nicht byteweise je Rahmen: der Antwort-Abgleich kodiert anders.
func vergleicheInhalte(a, b string, dek *Dekompressor) error {
	la, err := OeffneSegment(a, dek)
	if err != nil {
		return err
	}
	defer la.Schliesse()
	lb, err := OeffneSegment(b, dek)
	if err != nil {
		return err
	}
	defer lb.Schliesse()
	for i := 0; ; i++ {
		da, ea := la.Naechster()
		db, eb := lb.Naechster()
		if errors.Is(ea, io.EOF) && errors.Is(eb, io.EOF) {
			return nil
		}
		if ea != nil || eb != nil {
			return fmt.Errorf("Datensatz %d: Original %v, neu %v", i, ea, eb)
		}
		if !gleicherDatensatz(da, db) {
			return fmt.Errorf("Datensatz %d (%s, %s) weicht ab", i, da.Strom, da.Zeit.Format(time.RFC3339))
		}
	}
}

func gleicherDatensatz(a, b Datensatz) bool {
	if !a.Zeit.Equal(b.Zeit) || a.Strom != b.Strom || a.Art != b.Art || a.Status != b.Status || len(a.Meta) != len(b.Meta) || !bytes.Equal(a.Inhalt, b.Inhalt) {
		return false
	}
	for k, v := range a.Meta {
		if w, ok := b.Meta[k]; !ok || w != v {
			return false
		}
	}
	return true
}
