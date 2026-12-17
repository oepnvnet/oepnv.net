package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/oepnvnet/server/internal/version"
)

func TestBeispielkonfigurationIstGueltig(t *testing.T) {
	var aus bytes.Buffer
	pfad := filepath.Join("..", "..", "deploy", "fahrtenschreiber.beispiel.toml")
	if err := fuehreAus([]string{"einstellungen", "-konfig", pfad}, &aus, func(string) string { return "" }); err != nil {
		t.Fatalf("Beispielkonfiguration ungültig: %v", err)
	}
	if !strings.Contains(aus.String(), "basis_url") || !strings.Contains(aus.String(), "realtime-free.pb") {
		t.Fatalf("Ausgabe enthält die Quellen nicht:\n%s", aus.String())
	}
}

func TestUnbekannterBefehl(t *testing.T) {
	err := fuehreAus([]string{"loesche-alles"}, &bytes.Buffer{}, os.Getenv)
	if err == nil || !strings.Contains(err.Error(), "sammler") {
		t.Fatalf("erwartet Liste der Befehle, bekam %v", err)
	}
}

func TestVersion(t *testing.T) {
	var aus bytes.Buffer
	if err := fuehreAus([]string{"version"}, &aus, func(string) string { return "" }); err != nil {
		t.Fatalf("version: %v", err)
	}
	if got := strings.TrimSpace(aus.String()); got != version.Version || got == "" {
		t.Fatalf("erwartet %q, bekam %q", version.Version, got)
	}
}

func TestMeldetest(t *testing.T) {
	leer := func(string) string { return "" }
	pfad := filepath.Join("..", "..", "deploy", "fahrtenschreiber.beispiel.toml")
	if err := fuehreAus([]string{"meldetest", "-konfig", pfad}, &bytes.Buffer{}, leer); err == nil || !strings.Contains(err.Error(), "benachrichtigung.ziele ist leer") {
		t.Fatalf("ohne Ziele: %v", err)
	}
	var titel, text string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		titel, text = r.Header.Get("Title"), string(b)
	}))
	defer srv.Close()
	konfig := filepath.Join(t.TempDir(), "f.toml")
	os.WriteFile(konfig, []byte("[benachrichtigung]\nziele = [\"ntfy:"+srv.URL+"/test\"]\n"), 0o600)
	var aus bytes.Buffer
	if err := fuehreAus([]string{"meldetest", "-konfig", konfig}, &aus, leer); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(titel, "Testmeldung") || !strings.Contains(text, "Testmeldung von ÖPNV Fahrtenschreiber") || !strings.Contains(aus.String(), "verschickt") {
		t.Fatalf("Titel %q, Text %q, Ausgabe %q", titel, text, aus.String())
	}
}

func TestMelde(t *testing.T) {
	leer := func(string) string { return "" }
	var titel, text string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		titel, text = r.Header.Get("Title"), string(b)
	}))
	defer srv.Close()
	konfig := filepath.Join(t.TempDir(), "f.toml")
	os.WriteFile(konfig, []byte("[benachrichtigung]\nziele = [\"ntfy:"+srv.URL+"/test\"]\n"), 0o600)
	if err := fuehreAus([]string{"melde", "-konfig", konfig}, &bytes.Buffer{}, leer); err == nil || !strings.Contains(err.Error(), "-titel und -text fehlen") {
		t.Fatalf("ohne Text: %v", err)
	}
	var aus bytes.Buffer
	if err := fuehreAus([]string{"melde", "-konfig", konfig, "-titel", "Dienst startet neu", "-text", "verarbeiter: 5 Neustarts", "-dringend"}, &aus, leer); err != nil {
		t.Fatal(err)
	}
	if titel != "Dienst startet neu" || text != "verarbeiter: 5 Neustarts" || !strings.Contains(aus.String(), "verschickt") {
		t.Fatalf("Titel %q, Text %q, Ausgabe %q", titel, text, aus.String())
	}
	pfad := filepath.Join("..", "..", "deploy", "fahrtenschreiber.beispiel.toml")
	if err := fuehreAus([]string{"melde", "-konfig", pfad, "-titel", "a", "-text", "b"}, &bytes.Buffer{}, leer); err == nil || !strings.Contains(err.Error(), "benachrichtigung.ziele ist leer") {
		t.Fatalf("ohne Ziele: %v", err)
	}
}
