package rekonstruktion

// Messungen und Vergleiche auf aufgenommenen echten Daten. Sie laufen nur mit FS_AUFNAHME=<Ordner>; der Ordner enthält
// fahrtenschreiber.toml (Konfiguration des Servers), die Fahrplandatei (fahrplan-<quelle>.fsplan) und Tagesdateien
// (tag-JJJJ-MM-TT.fstag), wie die Auskunft sie in auskunft.tag_dateien schreibt. FS_AUFNAHME_JETZT setzt „jetzt“
// (Vorgabe 2026-12-16 12:00); Tage davor kommen aus den Tagesdateien, fehlende Tage bleiben ohne Echtzeit.
//
//	FS_AUFNAHME=C:/aufnahme go test -run '^$' -bench Aufnahme -benchtime 20x ./internal/rekonstruktion
//	FS_AUFNAHME=C:/aufnahme go test -run TestAufnahme ./internal/rekonstruktion

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/oepnvnet/server/internal/einstellungen"
)

// aufnahmeQuelle liefert nur die Version der Fahrplandatei; Echtzeit kommt allein aus den Tagesdateien.
type aufnahmeQuelle struct{ version string }

func (q aufnahmeQuelle) NeuesteVersion(context.Context, string) (string, error) {
	return q.version, nil
}
func (q aufnahmeQuelle) LadeFahrplan(context.Context, string, string, *time.Location) (*Fahrplan, error) {
	return nil, errors.New("Die Aufnahme enthält keinen passenden Fahrplan (Fahrplandatei fehlt oder passt nicht).")
}
func (q aufnahmeQuelle) LadeEchtzeit(context.Context, *Fahrplan, *Zeitleiste, Echtzeitplan) error {
	return nil
}
func (q aufnahmeQuelle) Meldungen(context.Context, []string, []string, []string, time.Time, time.Time) ([]Meldung, error) {
	return nil, nil
}

var (
	aufnahmeEinmal sync.Once
	aufnahmeA      *Auskunft
	aufnahmeFehler error
)

func aufnahmeAuskunft(tb testing.TB) *Auskunft {
	tb.Helper()
	ordner := os.Getenv("FS_AUFNAHME")
	if ordner == "" {
		tb.Skip("FS_AUFNAHME fehlt (Ordner mit aufgenommenen Daten)")
	}
	aufnahmeEinmal.Do(func() { aufnahmeA, aufnahmeFehler = ladeAufnahme(ordner) })
	if aufnahmeFehler != nil {
		tb.Fatal(aufnahmeFehler)
	}
	return aufnahmeA
}

func ladeAufnahme(ordner string) (*Auskunft, error) {
	e, err := einstellungen.Lade(filepath.Join(ordner, "fahrtenschreiber.toml"), nil)
	if err != nil {
		return nil, err
	}
	ae := e.Auskunft
	ae.TagDateien = ordner
	treffer, _ := filepath.Glob(filepath.Join(ordner, "fahrplan-"+ae.FahrplanQuelle+fahrplanDateiEndung))
	if len(treffer) == 0 {
		return nil, fmt.Errorf("keine Fahrplandatei für %s in %s", ae.FahrplanQuelle, ordner)
	}
	f, err := os.Open(treffer[0])
	if err != nil {
		return nil, err
	}
	kennung := make([]byte, len(fahrplanDateiKennung)+4)
	io.ReadFull(f, kennung)
	k := make([]byte, int(kennung[len(kennung)-4])|int(kennung[len(kennung)-3])<<8|int(kennung[len(kennung)-2])<<16)
	io.ReadFull(f, k)
	f.Close()
	var kopf fahrplanDateiKopf
	if err := json.Unmarshal(k, &kopf); err != nil {
		return nil, err
	}
	a, err := NeueAuskunft(ae, aufnahmeQuelle{kopf.Version}, NeueGeo("http://127.0.0.1:1", "", "test", time.Second), slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn})))
	if err != nil {
		return nil, err
	}
	jetzt := time.Date(2026, 12, 16, 12, 0, 0, 0, a.zone)
	if s := os.Getenv("FS_AUFNAHME_JETZT"); s != "" {
		if jetzt, err = a.ParseZeit(s); err != nil {
			return nil, err
		}
	}
	a.jetzt = func() time.Time { return jetzt }
	if err := a.Aktualisiere(context.Background()); err != nil {
		return nil, err
	}
	a.tagDateienLaufen.Wait()
	return a, nil
}

// aufnahmeZeit liest eine Ortszeit der Aufnahme.
func aufnahmeZeit(tb testing.TB, a *Auskunft, s string) time.Time {
	t, err := a.ParseZeit(s)
	if err != nil {
		tb.Fatal(err)
	}
	return t
}

func BenchmarkAufnahmeBahntafel(b *testing.B) {
	a := aufnahmeAuskunft(b)
	t := aufnahmeZeit(b, a, "2026-12-15 17:00")
	for _, name := range []string{"Hamburg Hbf", "Köln Hbf", "Göttingen"} {
		if _, err := a.Bahntafel(context.Background(), name, t, "ab", "", nil); err != nil { // lädt die Tage
			b.Fatal(err)
		}
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if _, err := a.Bahntafel(context.Background(), name, t, "ab", "", nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkAufnahmeKartenlage(b *testing.B) {
	a := aufnahmeAuskunft(b)
	t := aufnahmeZeit(b, a, "2026-12-15 13:37")
	b.Run("ganz Deutschland, ohne Zwischenspeicher", func(b *testing.B) {
		for b.Loop() {
			a.karte.mu.Lock()
			a.karte.lagen, a.karte.reihe = map[kartenSchluessel]*Kartenlage{}, nil
			a.karte.mu.Unlock()
			if _, err := a.Kartenlage(context.Background(), t, true, verkehrAus("")); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkAufnahmeReiseEinzeln(b *testing.B) {
	a := aufnahmeAuskunft(b)
	ab := aufnahmeZeit(b, a, "2026-12-15 08:00")
	if _, err := a.Reise(context.Background(), "Kassel Hbf", "Göttingen", ab); err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if _, err := a.Reise(context.Background(), "Kassel Hbf", "Göttingen", ab); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkAufnahmeFahrplanDatei(b *testing.B) {
	a := aufnahmeAuskunft(b)
	for b.Loop() {
		start := time.Now()
		p, ok := a.ladeFahrplanDatei(a.p.Version)
		if !ok {
			b.Fatal("Fahrplandatei nicht gelesen")
		}
		lesen := time.Since(start)
		NeuesNetz(p, a.e)
		b.ReportMetric(lesen.Seconds(), "s_lesen")
		b.ReportMetric((time.Since(start) - lesen).Seconds(), "s_netz")
	}
}
