//go:build e2e

// Package e2e prüft die ganze Kette mit echten, aufgezeichneten Antworten: Rohspeicher wie beim Sammler,
// Verarbeiter nach ClickHouse, Auskunft mit ihren öffentlichen Schnittstellen.
//
// Die Antworten in testdata sind aus der Aufzeichnung geschnitten: der DELFI-Fahrplan vom 13.12.2026 mit
// sieben Fahrten der Linien RB83, RB5 und RT5 durch Kassel Hauptbahnhof und drei GTFS-RT-Antworten von
// delfi_original_rt vom 16.12.2026 (07:40, 08:00 und 08:20 Ortszeit), gefiltert auf genau diese Fahrten.
// antworten.json nennt Abrufzeit, Strom und Kopfzeilen jeder Antwort.
//
// Läuft mit go test -tags e2e ./internal/e2e/... und FS_TEST_CLICKHOUSE=host:port sowie
// FS_TEST_CLICKHOUSE_PASSWORT; die Datenbank fahrtenschreiber_e2e wird dabei gelöscht und neu angelegt.
package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"

	"github.com/oepnvnet/server/internal/datenbank"
	"github.com/oepnvnet/server/internal/einstellungen"
	"github.com/oepnvnet/server/internal/rekonstruktion"
	"github.com/oepnvnet/server/internal/rohspeicher"
	"github.com/oepnvnet/server/internal/verarbeitung"
)

const datenbankName = "fahrtenschreiber_e2e"

// antwort ist ein Eintrag aus testdata/antworten.json: eine aufgezeichnete Antwort mit Abrufzeit.
type antwort struct {
	Quelle string            `json:"quelle"`
	Datei  string            `json:"datei"`
	Zeit   time.Time         `json:"zeit"`
	Strom  string            `json:"strom"`
	Status int               `json:"status"`
	Meta   map[string]string `json:"meta"`
}

// protokoll sammelt die Logs aller Dienste und zeigt sie nur, wenn der Test fehlschlägt.
type protokoll struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (p *protokoll) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.buf.Write(b)
}

func (p *protokoll) String() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.buf.String()
}

func TestKette(t *testing.T) {
	adresse := os.Getenv("FS_TEST_CLICKHOUSE")
	if adresse == "" {
		t.Skip("FS_TEST_CLICKHOUSE nicht gesetzt")
	}
	passwort := os.Getenv("FS_TEST_CLICKHOUSE_PASSWORT")
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Minute)
	defer stop()

	prot := &protokoll{}
	log := slog.New(slog.NewTextHandler(prot, nil))
	t.Cleanup(func() {
		if t.Failed() {
			t.Log("Log der Dienste:\n" + prot.String())
		}
	})

	e := einstellungen.Vorgaben()
	wurzel := t.TempDir()
	e.Rohspeicher.Pfad = filepath.Join(wurzel, "roh")
	e.Rohspeicher.WoerterbuchPfad = filepath.Join(wurzel, "woerterbuecher") // fehlt: ohne Wörterbuch
	e.ClickHouse.Adresse, e.ClickHouse.Datenbank = adresse, datenbankName
	e.Quellen = map[string]einstellungen.Quelle{
		"delfi_original_gtfs": e.Quellen["delfi_original_gtfs"],
		"delfi_original_rt":   e.Quellen["delfi_original_rt"],
	}

	leereDatenbank(t, ctx, e.ClickHouse, passwort)
	ch, err := datenbank.Verbinde(ctx, e.ClickHouse, passwort)
	if err != nil {
		t.Fatal(err)
	}
	defer ch.Schliesse()

	// 1. Antworten in den Rohspeicher, wie der Sammler sie ablegt
	antworten := leseAntworten(t)
	je := map[string]int{}
	for _, q := range []string{"delfi_original_gtfs", "delfi_original_rt"} {
		qe := e.Quellen[q]
		komp, err := rohspeicher.NeuerKompressor(e.Rohspeicher.ZstdStufe, nil)
		if err != nil {
			t.Fatal(err)
		}
		s, err := rohspeicher.NeuerSchreiber(rohspeicher.SchreiberOptionen{Wurzel: e.Rohspeicher.Pfad, Quelle: q, Zerlegung: qe.Zerlegung,
			VollstandAbstand: e.Rohspeicher.VollstandAbstand.D(), Kompressor: komp, Log: log})
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range antworten {
			if a.Quelle != q {
				continue
			}
			inhalt, err := os.ReadFile(filepath.Join("testdata", a.Datei))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.Schreibe(rohspeicher.Datensatz{Zeit: a.Zeit, Strom: a.Strom, Art: rohspeicher.ArtAntwort, Status: a.Status, Meta: a.Meta, Inhalt: inhalt}); err != nil {
				t.Fatal(err)
			}
			je[q]++
		}
		if err := s.Schliesse(); err != nil {
			t.Fatal(err)
		}
	}

	// 2. Verarbeiter: Fahrplan, dann Echtzeit
	v, err := verarbeitung.Neu(e, ch, log)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"delfi_original_gtfs", "delfi_original_rt"} {
		if err := v.Durchlauf(ctx, q); err != nil {
			t.Fatalf("Durchlauf %s: %v", q, err)
		}
		st := v.Staende()[q]
		if st.Datensaetze != uint64(je[q]) || st.Quarantaene != 0 {
			t.Fatalf("%s: %d Datensätze verarbeitet (erwartet %d), %d in der Quarantäne", q, st.Datensaetze, je[q], st.Quarantaene)
		}
	}

	// 3. Auskunft im Prozess, nur mit dem, was die Fixture liefert
	a := e.Auskunft
	a.EchtzeitVorrang = []string{"delfi_original_rt"}
	a.IRISGattungen, a.SollzeitenErsatz = nil, nil
	a.Vorladen, a.TagDateien, a.KarteStreckenDatei, a.NinaURL = false, "", "", ""
	a.ReiseZeitenNachtStunde = -1
	// Orte der Anfragen sind Haltestellen; Photon darf nie gefragt werden
	geo := rekonstruktion.NeueGeo("http://127.0.0.1:1/api", a.PhotonParameter, e.Abruf.Nutzeragent, time.Second)
	ak, err := rekonstruktion.NeueAuskunft(a, rekonstruktion.CHQuelle{CH: ch}, geo, log)
	if err != nil {
		t.Fatal(err)
	}
	lauf, ende := context.WithCancel(ctx)
	fertig := make(chan struct{})
	go func() {
		defer close(fertig)
		ak.Lauf(lauf)
	}()
	defer func() {
		ende()
		<-fertig
	}()
	for z := ak.Zustand(); !z.Bereit; z = ak.Zustand() {
		if z.Fehler != "" {
			t.Fatalf("Auskunft lädt den Fahrplan nicht: %s", z.Fehler)
		}
		select {
		case <-ctx.Done():
			t.Fatal("Auskunft wurde nicht bereit")
		case <-time.After(50 * time.Millisecond):
		}
	}
	if z := ak.Zustand(); z.Fahrten != 7 {
		t.Fatalf("Fahrplan mit %d Fahrten geladen, erwartet 7", z.Fahrten)
	}
	h := ak.OeffentlicherHandler()

	t.Run("abfahrten", func(t *testing.T) {
		var tafel rekonstruktion.Tafel
		frage(t, h, "/karte/tafel", url.Values{"bahnhof": {"Kassel Hauptbahnhof"}, "art": {"ab"}, "zeit": {"2026-12-16 07:40"}}, &tafel)
		if tafel.Wissen != "ist" {
			t.Errorf("Wissensstand %q, erwartet ist", tafel.Wissen)
		}
		// Soll aus stop_times.txt, Ist aus der letzten Angabe der Echtzeit vor dem Ende des Tages
		pruefeZeilen(t, tafel.Zeilen, []zeile{
			{"07:42", "07:42", "RT5", "20486", "Kassel Auestadion"},
			{"07:46", "07:48", "RB83", "24006", "Göttingen"},
			{"07:47", "07:50", "RT5", "20493", "Melsungen Bahnhof"},
			{"08:11", "08:11", "RB5", "24221", "Fulda Bahnhof"},
			{"08:46", "08:46", "RB83", "24008", "Göttingen"},
		})
	})

	t.Run("ankuenfte", func(t *testing.T) {
		var tafel rekonstruktion.Tafel
		frage(t, h, "/karte/tafel", url.Values{"bahnhof": {"Kassel Hauptbahnhof"}, "art": {"an"}, "zeit": {"2026-12-16 07:40"}}, &tafel)
		pruefeZeilen(t, tafel.Zeilen, []zeile{
			// ohne eigene Angabe: +1 min von Kassel-Wilhelmshöhe übernommen
			{"07:39", "07:40", "RT5", "20486", "Melsungen Bahnhof"},
			{"07:43", "07:44", "RB83", "24051", "Eschwege Stadtbahnhof"},
			{"07:43", "07:43", "RT5", "20493", "Kassel Auestadion"},
			{"07:47", "07:54", "RB5", "24210", "Fulda Bahnhof"},
		})
	})

	t.Run("reise", func(t *testing.T) {
		var ant rekonstruktion.Antwort
		frage(t, h, "/reise/einzeln", url.Values{"von": {"Kassel Hauptbahnhof"}, "nach": {"Hedemünden"}, "ab": {"2026-12-16 07:40"}}, &ant)
		if ant.Betriebstag != "2026-12-16" {
			t.Errorf("Betriebstag %s", ant.Betriebstag)
		}
		// RB83 24006: ab Kassel 07:46, laut Echtzeit 07:48; an Hedemünden 08:12, laut Echtzeit 08:16
		for name, f := range map[string]rekonstruktion.Fassung{"soll": ant.Soll, "realistisch": ant.Realistisch, "rueckblickend": ant.Rueckblickend} {
			if !f.Erreicht || f.Ankunft == nil {
				t.Errorf("%s: Ziel nicht erreicht", name)
				continue
			}
			erwartet := "08:16"
			if name == "soll" {
				erwartet = "08:12"
			}
			if got := uhr(*f.Ankunft); got != erwartet {
				t.Errorf("%s: Ankunft %s, erwartet %s", name, got, erwartet)
			}
		}
		if g := ant.Realistisch.GegenSollMin; g == nil {
			t.Error("realistisch ohne Abweichung gegen Soll, erwartet 4 Minuten")
		} else if *g != 4 {
			t.Errorf("realistisch gegen Soll: %d Minuten, erwartet 4", *g)
		}
		var fahrt *rekonstruktion.AbschnittAusgabe
		for i := range ant.Realistisch.Abschnitte {
			if ant.Realistisch.Abschnitte[i].Art == "fahrt" {
				fahrt = &ant.Realistisch.Abschnitte[i]
			}
		}
		if fahrt == nil {
			t.Fatalf("realistische Reise ohne Fahrt: %+v", ant.Realistisch.Abschnitte)
		}
		if fahrt.Linie != "RB83" || fahrt.Nummer != "24006" || fahrt.FahrtID != "3522501014" || !fahrt.Echtzeit {
			t.Errorf("Fahrt %s %s (%s), Echtzeit %v; erwartet RB83 24006 (3522501014) mit Echtzeit", fahrt.Linie, fahrt.Nummer, fahrt.FahrtID, fahrt.Echtzeit)
		}
		if fahrt.SollAb == nil || fahrt.SollAn == nil || uhr(*fahrt.SollAb) != "07:46" || uhr(fahrt.Ab) != "07:48" || uhr(*fahrt.SollAn) != "08:12" || uhr(fahrt.An) != "08:16" {
			t.Errorf("Zeiten der Fahrt: soll %v–%v, ist %s–%s; erwartet 07:46–08:12, ist 07:48–08:16", fahrt.SollAb, fahrt.SollAn, uhr(fahrt.Ab), uhr(fahrt.An))
		}
	})
}

// zeile ist eine erwartete Zeile der Tafel: Soll, Ist (Ortszeit), Linie, Zugnummer, Ziel oder Herkunft.
type zeile struct{ soll, ist, linie, nummer, richtung string }

func pruefeZeilen(t *testing.T, ist []rekonstruktion.TafelZeile, erwartet []zeile) {
	t.Helper()
	var bekommen []zeile
	for _, z := range ist {
		x := zeile{uhr(z.Soll), "", z.Linie, z.Nummer, z.Richtung}
		if z.Ist != nil {
			x.ist = uhr(*z.Ist)
		}
		bekommen = append(bekommen, x)
		if z.Status != "planmäßig" {
			t.Errorf("%s %s um %s: Status %q, erwartet planmäßig", z.Linie, z.Nummer, x.soll, z.Status)
		}
		if z.Ist != nil && (z.Verspaetung == nil || *z.Verspaetung != z.Ist.Sub(z.Soll).Minutes()) {
			t.Errorf("%s %s um %s: Verspätung %v passt nicht zu Soll und Ist", z.Linie, z.Nummer, x.soll, z.Verspaetung)
		}
	}
	if len(bekommen) != len(erwartet) {
		t.Fatalf("%d Zeilen, erwartet %d:\n%v", len(bekommen), len(erwartet), bekommen)
	}
	for i := range erwartet {
		if bekommen[i] != erwartet[i] {
			t.Errorf("Zeile %d: %+v, erwartet %+v", i, bekommen[i], erwartet[i])
		}
	}
}

var berlin = func() *time.Location {
	z, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		panic(err)
	}
	return z
}()

func uhr(t time.Time) string { return t.In(berlin).Format("15:04") }

// frage ruft eine öffentliche Schnittstelle der Auskunft auf und liest die JSON-Antwort nach ziel.
func frage(t *testing.T, h http.Handler, pfad string, q url.Values, ziel any) {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, pfad+"?"+q.Encode(), nil))
	b, _ := io.ReadAll(w.Result().Body)
	if w.Code != http.StatusOK {
		t.Fatalf("GET %s?%s: Status %d: %s", pfad, q.Encode(), w.Code, b)
	}
	if err := json.Unmarshal(b, ziel); err != nil {
		t.Fatalf("GET %s: Antwort nicht lesbar: %v\n%s", pfad, err, b)
	}
}

func leseAntworten(t *testing.T) []antwort {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "antworten.json"))
	if err != nil {
		t.Fatal(err)
	}
	var a []antwort
	if err := json.Unmarshal(b, &a); err != nil {
		t.Fatal(err)
	}
	return a
}

// leereDatenbank löscht die Datenbank des Tests, damit Stand und Zeilen früherer Läufe nicht mitzählen.
func leereDatenbank(t *testing.T, ctx context.Context, e einstellungen.ClickHouse, passwort string) {
	t.Helper()
	conn, err := clickhouse.Open(&clickhouse.Options{Addr: []string{e.Adresse}, Auth: clickhouse.Auth{Database: "default", Username: e.Benutzer, Password: passwort}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+datenbankName+" SYNC"); err != nil {
		t.Fatalf("Datenbank %s lässt sich nicht löschen: %v", datenbankName, err)
	}
}
