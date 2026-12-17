package sammler

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/oepnvnet/server/internal/abruf"
	"github.com/oepnvnet/server/internal/einstellungen"
	"github.com/oepnvnet/server/internal/werkzeuge"
)

func TestSammlerZeichnetAuf(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "antwort %d", n.Add(1))
	}))
	defer srv.Close()

	dir := t.TempDir()
	e := einstellungen.Vorgaben()
	e.Rohspeicher.Pfad = filepath.Join(dir, "roh")
	e.Rohspeicher.WoerterbuchPfad = filepath.Join(dir, "wb")
	e.Rohspeicher.ZstdStufe = 3
	e.Rohspeicher.ZustandPfad = filepath.Join(dir, "zustand")
	e.Status.Adresse = "127.0.0.1:0"
	q := einstellungen.NeueQuelleVorlage()
	q.URLs = []string{srv.URL + "/feed"}
	q.Intervall = einstellungen.Dauer(time.Second)
	e.Quellen = map[string]einstellungen.Quelle{"test": q}

	s, err := Baue(e, func(string) string { return "" }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer stop()
	if err := s.Lauf(ctx); err != nil {
		t.Fatal(err)
	}
	if n.Load() < 2 {
		t.Fatalf("erwartet mindestens 2 Abrufe, bekam %d", n.Load())
	}
	var aus bytes.Buffer
	if err := werkzeuge.Rohauszug(&aus, e.Rohspeicher, "test", time.Now().UTC(), srv.URL+"/feed", time.Time{}); err != nil {
		t.Fatal(err)
	}
	// Ein Abruf, der beim Beenden noch lief, zählt am Server mit und endet als Fehler-Datensatz.
	// Deshalb reicht: letzte gespeicherte Antwort ist eine echte Serverantwort aus diesem Lauf.
	var nr int32
	if _, err := fmt.Sscanf(aus.String(), "antwort %d", &nr); err != nil || nr < 2 || nr > n.Load() {
		t.Fatalf("Rohauszug %q passt nicht zu %d Serverabrufen", aus.String(), n.Load())
	}
	aus.Reset()
	werkzeuge.Rohauszug(&aus, e.Rohspeicher, "test", time.Now().UTC(), "", time.Time{})
	if !strings.Contains(aus.String(), "_betrieb") {
		t.Fatalf("Start- und Stopp-Datensätze fehlen:\n%s", aus.String())
	}
}

func TestOhneAktiveQuelle(t *testing.T) {
	e := einstellungen.Vorgaben()
	e.Rohspeicher.Pfad = t.TempDir()
	e.Rohspeicher.ZustandPfad = t.TempDir()
	for n, q := range e.Quellen {
		q.Aktiv = false
		e.Quellen[n] = q
	}
	_, err := Baue(e, func(string) string { return "" }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err == nil || !strings.Contains(err.Error(), "aktiv = true") {
		t.Fatalf("erwartet Hinweis auf aktive Quelle, bekam %v", err)
	}
}

func TestZustandWirdGesichert(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"e1"`)
		fmt.Fprint(w, "inhalt")
	}))
	defer srv.Close()
	dir := t.TempDir()
	e := einstellungen.Vorgaben()
	e.Rohspeicher.Pfad = filepath.Join(dir, "roh")
	e.Rohspeicher.WoerterbuchPfad = filepath.Join(dir, "wb")
	e.Rohspeicher.ZustandPfad = filepath.Join(dir, "zustand")
	e.Status.Adresse = "127.0.0.1:0"
	q := einstellungen.NeueQuelleVorlage()
	q.URLs = []string{srv.URL + "/a"}
	e.Quellen = map[string]einstellungen.Quelle{"test": q}
	s, err := Baue(e, func(string) string { return "" }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer stop()
	if err := s.Lauf(ctx); err != nil {
		t.Fatal(err)
	}
	z, err := abruf.LadeZustand(filepath.Join(e.Rohspeicher.ZustandPfad, "abruf.json"))
	if err != nil || z[srv.URL+"/a"].ETag != `"e1"` {
		t.Fatalf("Zustand nach dem Lauf: %+v, %v", z, err)
	}
	s2, err := Baue(e, func(string) string { return "" }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if d := s2.laeufe[0].Verzoegerung; d <= 0 || d > time.Minute {
		t.Fatalf("nach Neustart erwartet Wartezeit bis zum Ende des Intervalls, bekam %s", d)
	}
}

// Beim Laden und Sichern fallen Einträge heraus, die länger als rohspeicher.zustand_behalten keinen Abruf hatten.
func TestZustandWirdBeschnitten(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "inhalt") }))
	defer srv.Close()
	dir := t.TempDir()
	e := einstellungen.Vorgaben()
	e.Rohspeicher.Pfad = filepath.Join(dir, "roh")
	e.Rohspeicher.WoerterbuchPfad = filepath.Join(dir, "wb")
	e.Rohspeicher.ZustandPfad = filepath.Join(dir, "zustand")
	e.Rohspeicher.ZustandBehalten = einstellungen.Dauer(6 * time.Hour) // anderer Wert als die Vorgabe
	e.Status.Adresse = "127.0.0.1:0"
	q := einstellungen.NeueQuelleVorlage()
	q.URLs = []string{srv.URL + "/a"}
	e.Quellen = map[string]einstellungen.Quelle{"test": q}
	jetzt := time.Now().UTC()
	vorher := map[string]abruf.StromZustand{
		"plan/1/261010/05": {LetzterVersuch: jetzt.Add(-7 * time.Hour), Inhalt: "alt"},
		"plan/1/261014/23": {LetzterVersuch: jetzt.Add(-5 * time.Hour), Inhalt: "frisch"},
	}
	if err := abruf.SichereZustand(filepath.Join(e.Rohspeicher.ZustandPfad, "abruf.json"), vorher); err != nil {
		t.Fatal(err)
	}
	s, err := Baue(e, func(string) string { return "" }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithTimeout(context.Background(), 1200*time.Millisecond)
	defer stop()
	if err := s.Lauf(ctx); err != nil {
		t.Fatal(err)
	}
	z, err := abruf.LadeZustand(filepath.Join(e.Rohspeicher.ZustandPfad, "abruf.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, da := z["plan/1/261010/05"]; da || z["plan/1/261014/23"].Inhalt != "frisch" || z[srv.URL+"/a"].LetzterVersuch.IsZero() {
		t.Fatalf("Zustand nach dem Lauf: %v", z)
	}
}
