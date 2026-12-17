package datenbank

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

var tabelleMuster = regexp.MustCompile(`(?s)CREATE TABLE IF NOT EXISTS (\w+) \((.*?)\n\) ENGINE`)

func TestSpaltenPassenZumSchema(t *testing.T) {
	gefunden := map[string]bool{}
	for _, m := range tabelleMuster.FindAllStringSubmatch(schemaSQL, -1) {
		name := m[1]
		var spalten []string
		for _, z := range strings.Split(m[2], "\n") {
			if f := strings.Fields(strings.TrimSpace(z)); len(f) > 0 {
				spalten = append(spalten, f[0])
			}
		}
		erwartet, ok := Spalten[name]
		if !ok {
			t.Errorf("Tabelle %s fehlt in Spalten", name)
			continue
		}
		if !slices.Equal(spalten, erwartet) {
			t.Errorf("Tabelle %s: Schema %v, Spalten %v", name, spalten, erwartet)
		}
		gefunden[name] = true
	}
	for name := range Spalten {
		if !gefunden[name] {
			t.Errorf("Spalten nennt %s, das Schema legt sie nicht an", name)
		}
	}
}

func TestAnweisungen(t *testing.T) {
	a := Anweisungen()
	arten := map[string]int{}
	for _, s := range a {
		arten[strings.Join(strings.Fields(s)[:2], " ")]++
	}
	if arten["CREATE TABLE"] != len(Spalten) || arten["CREATE OR"] != 3 || arten["CREATE TABLE"]+arten["CREATE OR"]+arten["ALTER TABLE"]+arten["DROP TABLE"] != len(a) {
		t.Fatalf("Anweisungen je Art %v, erwartet %d Tabellen, 3 Sichten und Umzüge", arten, len(Spalten))
	}
	for _, s := range a {
		if strings.HasSuffix(s, ";") || strings.HasPrefix(s, "--") {
			t.Fatalf("Anweisung nicht sauber getrennt: %q", s[:40])
		}
	}
}

func TestSpeicherPrueftSpaltenzahl(t *testing.T) {
	s := NeuerSpeicher()
	if err := s.Schreibe(context.Background(), "betriebsereignis", [][]any{{"q", 1, "start", "", ""}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Schreibe(context.Background(), "betriebsereignis", [][]any{{"q"}}); err == nil {
		t.Fatal("falsche Spaltenzahl soll scheitern")
	}
	if err := s.Schreibe(context.Background(), "gibtsnicht", nil); err == nil {
		t.Fatal("unbekannte Tabelle soll scheitern")
	}
}

func TestAlsText(t *testing.T) {
	tag := time.Date(2026, 10, 6, 0, 0, 0, 0, time.UTC)
	if alsText(tag) != "2026-10-06" || alsText(tag.Add(90*time.Minute)) != "2026-10-06 01:30:00" || alsText((*time.Time)(nil)) != "" || alsText(uint64(7)) != "7" {
		t.Fatalf("Formatierung: %q %q", alsText(tag), alsText(tag.Add(90*time.Minute)))
	}
}

// Ein Checkout mit CRLF (core.autocrlf unter Windows) liefert dieselben Anweisungen (#24).
func TestAnweisungenMitCRLF(t *testing.T) {
	lf := Anweisungen()
	alt := schemaSQL
	defer func() { schemaSQL = alt }()
	schemaSQL = strings.ReplaceAll(strings.ReplaceAll(alt, "\r", ""), "\n", "\r\n")
	crlf := Anweisungen()
	if len(crlf) != len(lf) {
		t.Fatalf("mit CRLF %d Anweisungen, mit LF %d", len(crlf), len(lf))
	}
	for i := range lf {
		if strings.ReplaceAll(crlf[i], "\r", "") != lf[i] {
			t.Fatalf("Anweisung %d weicht ab: %q", i, crlf[i][:40])
		}
	}
}
