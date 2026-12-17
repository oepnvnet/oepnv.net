package rekonstruktion

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/oepnvnet/server/internal/nutzung"
)

type nutzSchreiber struct{ zeilen [][]any }

func (s *nutzSchreiber) Schreibe(_ context.Context, _ string, z [][]any) error {
	s.zeilen = append(s.zeilen, z...)
	return nil
}

func (s *nutzSchreiber) summe(art, name string) (anzahl, besucher uint64) {
	for _, z := range s.zeilen {
		if z[1] == art && z[2] == name {
			anzahl += z[3].(uint64)
			besucher += z[4].(uint64)
		}
	}
	return
}

func zaehlerFuerTest(s *nutzSchreiber) *nutzung.Zaehler {
	return nutzung.Neu(nutzung.Optionen{Zone: time.UTC, Takt: time.Minute, IPKopf: "X-Real-Ip", Bots: regexp.MustCompile(`(?i)bot|whatsapp`), Mobil: regexp.MustCompile(`(?i)mobi`),
		DNT: true, Ereignisse: []string{"sicht", "suche"}, SchluesselMax: 40, JeMinute: 2, SchluesselJeTag: 100,
		DauerStufen: []time.Duration{time.Second, 5 * time.Second}, OhneDauer: []string{"GET /assets/"}}, s, nil)
}

func hole(h http.Handler, methode, pfad, ip, ua, koerper string, kopf ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(methode, pfad, strings.NewReader(koerper))
	r.Header.Set("X-Real-Ip", ip)
	r.Header.Set("User-Agent", ua)
	for i := 0; i+1 < len(kopf); i += 2 {
		r.Header.Set(kopf[i], kopf[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// Aufrufe der Seiten und geöffnete Teilen-Links zählen Besucher; Roboter zählen für sich, Abfahrtstafeln nach Bahnhof.
func TestZaehlenImOeffentlichenHandler(t *testing.T) {
	s := &nutzSchreiber{}
	a := &Auskunft{}
	a.MitNutzung(zaehlerFuerTest(s))
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	h := a.zaehlen(ok)
	hole(h, "GET", "/", "1.1.1.1", "Firefox Mobi", "", "Referer", "https://suche.example/?q=bahn")
	hole(h, "GET", "/", "1.1.1.1", "Firefox Mobi", "")              // derselbe Besucher: ein zweiter Aufruf
	hole(h, "GET", "/ort/K%C3%B6ln", "1.1.1.1", "Firefox Mobi", "") // jede Seite der Oberfläche zählt als Aufruf
	hole(h, "GET", "/zahlen", "1.1.1.1", "Firefox Mobi", "")
	hole(h, "GET", "/", "2.2.2.2", "Googlebot", "")                       // zählt nicht als Besucher
	hole(h, "GET", "/", "3.3.3.3", "Firefox", "", "DNT", "1")             // zählt nicht
	hole(h, "GET", "/teilen/eyJ4", "1.1.1.1", "Firefox Mobi", "")         // Teilen-Link geöffnet
	hole(h, "GET", "/teilen/eyJ4", "9.9.9.9", "WhatsApp/2.2", "")         // Link-Vorschau
	hole(h, "GET", "/teilen/eyJ4/vorschau.png", "1.1.1.1", "Firefox", "") // das Bild zählt nicht
	hole(h, "GET", "/karte/tafel?bahnhof=K%C3%B6ln%20Hbf", "1.1.1.1", "Firefox", "")
	hole(h, "GET", "/karte/tafel?bahnhof=K%C3%B6ln%20Hbf", "1.1.1.1", "Firefox", "") // Nachladen derselben Tafel
	hole(h, "POST", "/", "1.1.1.1", "Firefox", "")                                   // nur GET zählt
	if err := a.nutzung.Leere(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n, b := s.summe("besucher", ""); n != 4 || b != 1 { // vier Aufrufe, ein Besucher; die Auswertung liest die Besucher
		t.Errorf("Besucher: %d/%d", n, b)
	}
	if n, _ := s.summe("aufruf", ""); n != 4 {
		t.Errorf("Aufrufe: %d", n)
	}
	if n, b := s.summe("geraet", "Mobil"); n != 4 || b != 1 {
		t.Errorf("Gerät: %d/%d", n, b)
	}
	if n, _ := s.summe("herkunft", "suche.example"); n != 1 {
		t.Errorf("Herkunft: %d", n)
	}
	if n, b := s.summe("teilen_oeffnen", ""); n != 1 || b != 1 {
		t.Errorf("Teilen geöffnet: %d/%d", n, b)
	}
	if n, b := s.summe("teilen_vorschau", ""); n != 1 || b != 0 {
		t.Errorf("Teilen Vorschau: %d/%d", n, b)
	}
	if n, b := s.summe("tafel", "Köln Hbf"); n != 2 || b != 1 {
		t.Errorf("Tafel: %d/%d", n, b)
	}
}

// Meldungen der Seite: nur erlaubte Arten, Bereinigung, Grenze je Minute; Roboter und DNT gehen ohne Fehler ins Leere.
func TestStatistikEreignis(t *testing.T) {
	s := &nutzSchreiber{}
	a := &Auskunft{}
	a.MitNutzung(zaehlerFuerTest(s))
	mux := http.NewServeMux()
	mux.HandleFunc("POST /statistik/ereignis", a.statistikEreignis)
	post := func(ip, ua, body string, kopf ...string) int {
		return hole(mux, "POST", "/statistik/ereignis", ip, ua, body, kopf...).Code
	}
	if c := post("1.1.1.1", "Firefox", `{"art":"suche","schluessel":"  bahnhof|Köln   Hbf "}`); c != 204 {
		t.Fatalf("gültig: %d", c)
	}
	if c := post("1.1.1.1", "Firefox", `{"art":"passwort","schluessel":"x"}`); c != 400 {
		t.Fatalf("unbekannte Art: %d", c)
	}
	if c := post("1.1.1.1", "Firefox", `{"art":"suche","schluessel":"  "}`); c != 400 {
		t.Fatalf("leerer Schlüssel: %d", c)
	}
	if c := post("1.1.1.1", "Firefox", `kein json`); c != 400 {
		t.Fatalf("kein JSON: %d", c)
	}
	if c := post("1.1.1.1", "Firefox", `{"art":"sicht","schluessel":"zahlen"}`); c != 204 {
		t.Fatalf("zweite gültige Meldung: %d", c)
	}
	if c := post("1.1.1.1", "Firefox", `{"art":"sicht","schluessel":"reise"}`); c != 429 { // je_minute = 2: abgewiesene Meldungen zählen nicht mit
		t.Fatalf("Grenze je Minute: %d", c)
	}
	if c := post("2.2.2.2", "Googlebot", `{"art":"suche","schluessel":"bahnhof|Bot"}`); c != 204 {
		t.Fatalf("Roboter: %d", c)
	}
	if c := post("3.3.3.3", "Firefox", `{"art":"suche","schluessel":"bahnhof|Dnt"}`, "Sec-GPC", "1"); c != 204 {
		t.Fatalf("Global Privacy Control: %d", c)
	}
	a.nutzung.Leere(context.Background())
	if n, b := s.summe("suche", "bahnhof|Köln Hbf"); n != 1 || b != 1 {
		t.Errorf("Suche: %d/%d", n, b)
	}
	if n, _ := s.summe("suche", "bahnhof|Bot"); n != 0 {
		t.Error("Roboter gezählt")
	}
	if n, _ := s.summe("suche", "bahnhof|Dnt"); n != 0 {
		t.Error("Besucher mit Global Privacy Control gezählt")
	}
	// ohne Zähler (statistik.aktiv = false) bleibt es still
	b := &Auskunft{}
	mux2 := http.NewServeMux()
	mux2.HandleFunc("POST /statistik/ereignis", b.statistikEreignis)
	if w := hole(mux2, "POST", "/statistik/ereignis", "1.1.1.1", "Firefox", `{"art":"suche","schluessel":"x"}`); w.Code != 204 {
		t.Fatalf("ohne Zähler: %d", w.Code)
	}
}

// Gefragte Verbindungen zählen unter den Namen der Haltestellen; Adressen und Koordinaten zählen ohne Namen.
func TestZaehleReise(t *testing.T) {
	s := &nutzSchreiber{}
	a := &Auskunft{}
	z := zaehlerFuerTest(s)
	a.MitNutzung(z)
	ctx := nutzung.MitBesucher(context.Background(), "abc")
	a.zaehleReise(ctx, Ort{Name: "Lübeck Hbf", Herkunft: "haltestelle"}, Ort{Name: "München Hbf", Herkunft: "halt"})
	a.zaehleReise(ctx, Ort{Name: "Musterstraße 5, Lübeck", Herkunft: "photon"}, Ort{Name: "München Hbf", Herkunft: "haltestelle"})
	a.zaehleReise(context.Background(), Ort{Name: "Kiel Hbf", Herkunft: "halt"}, Ort{Name: "Hamburg Hbf", Herkunft: "halt"}) // ohne Besucher: nächtlicher Lauf
	z.Leere(context.Background())
	if n, _ := s.summe("reise", "Lübeck Hbf → München Hbf"); n != 1 {
		t.Errorf("Verbindung: %d", n)
	}
	if n, _ := s.summe("reise_adresse", ""); n != 1 {
		t.Errorf("Adresse: %d", n)
	}
	if n, _ := s.summe("reise_ziel", "München Hbf"); n != 2 {
		t.Errorf("Ziel: %d", n)
	}
	for _, zl := range s.zeilen {
		if strings.Contains(zl[2].(string), "Musterstraße") || strings.Contains(zl[2].(string), "Kiel") {
			t.Errorf("unerwarteter Name: %v", zl)
		}
	}
}

// Der öffentliche Handler misst die Antwortzeit unter dem Muster der Route, auch bei POST, und zählt Fehler; Dateien nicht.
func TestAntwortzeitImHandler(t *testing.T) {
	s := &nutzSchreiber{}
	a := &Auskunft{}
	a.MitNutzung(zaehlerFuerTest(s))
	mux := http.NewServeMux()
	mux.HandleFunc("POST /muster/viel", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("GET /muster/kaputt", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	mux.HandleFunc("GET /assets/", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("x")) })
	mux.HandleFunc("GET /reise/einzeln", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	h := a.zaehlen(mux)
	hole(h, "POST", "/muster/viel", "1.1.1.1", "Firefox", "")
	hole(h, "GET", "/muster/kaputt", "1.1.1.1", "Firefox", "")
	hole(h, "GET", "/assets/index-ab12.js", "1.1.1.1", "Firefox", "")
	hole(h, "GET", "/reise/einzeln?von=a", "1.1.1.1", "Firefox", "")
	hole(h, "GET", "/gibt-es-nicht", "1.1.1.1", "Firefox", "")
	a.nutzung.Leere(context.Background())
	if n, _ := s.summe("antwort", "/muster/viel|bis 1 s"); n != 1 {
		t.Errorf("POST: %d", n)
	}
	if n, _ := s.summe("antwort", "/muster/kaputt|Fehler"); n != 1 {
		t.Errorf("Fehler: %d", n)
	}
	if n, _ := s.summe("reise_einzeln", ""); n != 1 {
		t.Errorf("Nachfahren: %d", n)
	}
	for _, z := range s.zeilen {
		if z[1] == "antwort" && (strings.Contains(z[2].(string), "assets") || strings.Contains(z[2].(string), "gibt-es")) {
			t.Errorf("unerwartet gezählt: %v", z)
		}
	}
}
