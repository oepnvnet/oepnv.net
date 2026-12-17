package editor

import (
	"encoding/json"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/oepnvnet/server/internal/einstellungen"
)

func TestAnwendung(t *testing.T) {
	w := httptest.NewRecorder()
	e := einstellungen.Vorgaben().Editor
	e.AnsichtName, e.SeoAdresse = "Verkehrs<schreiber>", "https://fahrtenschreiber.test" // andere Werte als die Vorgaben
	e.QuellcodeURL = "https://git.example.org/fork?a=1&b=2"
	StartHandler(e).ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	s := w.Body.String()
	for _, teil := range []string{`<title>Verkehrs&lt;schreiber&gt;: Bus und Bahn`, `<link rel="canonical" href="https://fahrtenschreiber.test/">`,
		`og:image" content="https://fahrtenschreiber.test/vorschau.png"`, `"name":"Verkehrs\u003cschreiber\u003e"`, `name="application-name" content="Verkehrs&lt;schreiber&gt;"`,
		`href="https://git.example.org/fork?a=1&amp;b=2"`, `Betrieben mit <a href="https://github.com/oepnvnet/server"`} {
		if !strings.Contains(s, teil) {
			t.Fatalf("Seite ohne %q", teil)
		}
	}
	ld := regexp.MustCompile(`(?s)<script type="application/ld\+json">(.*?)</script>`).FindStringSubmatch(s)
	var struktur map[string]any
	if ld == nil || json.Unmarshal([]byte(ld[1]), &struktur) != nil || struktur["url"] != "https://fahrtenschreiber.test/" {
		t.Fatalf("strukturierte Daten: %v", ld)
	}
	if strings.Contains(s, "%%") {
		t.Fatalf("Platzhalter übrig: %s", s[strings.Index(s, "%%")-40:strings.Index(s, "%%")+40])
	}
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("Seite: %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	for _, teil := range []string{`id="auswahl"`, `id="karte"`, `id="ergebnis"`, `id="schalter"`, "Expertenmodus", "So kommst du gut an"} {
		if !strings.Contains(s, teil) {
			t.Fatalf("Seite ohne %q", teil)
		}
	}
	// jede eingebundene Datei unter /gestalt/ muss es geben
	g := GestaltHandler()
	for _, m := range regexp.MustCompile(`"(/gestalt/[^"]+)"`).FindAllStringSubmatch(s, -1) {
		w := httptest.NewRecorder()
		g.ServeHTTP(w, httptest.NewRequest("GET", m[1], nil))
		if w.Code != 200 {
			t.Errorf("%s: %d", m[1], w.Code)
		}
	}
}

// Die Skripte rufen die Schnittstellen der Auskunft; fehlt eine, bleibt eine Sicht leer.
func TestSkripteNutzenSchnittstellen(t *testing.T) {
	inhalt := ""
	for _, f := range []string{"app.js", "karte.js", "ueberblick.js", "orte.js", "puls.js", "lage.js", "erkunden.js", "abfrage.js", "reise.js", "zahlen.js", "aufzuege.js", "tafel.js", "anschluss.js", "strecken.js", "waechter.js", "ladefenster.js"} {
		b, err := gestalt.ReadFile("web/gestalt/" + f)
		if err != nil {
			t.Fatal(err)
		}
		inhalt += string(b)
	}
	for _, pfad := range []string{"/karte/konfig", "/erkunden/verzeichnis", "/erkunden/abfrage", "/erkunden/karte", "/erkunden/pivot", "/editor/werte", "/editor/abfrage",
		"/muster/ursachen", "/muster/entstehung", "/muster/puffer", "/muster/anlagen", "/muster/anlagen/lage", "/muster/anlagen/uebersicht", "/muster/gleiswechsel", "/muster/leihfahrzeuge/punkt", "/muster/leihfahrzeuge/karte", "/muster/leihfahrzeuge/bahnhof", "/karte/lage?", "/karte/halt?", "/karte/baustellen?", "/karte/warnungen", "/karte/namen?", "/muster/zahlen?", "/start/zahlen", "/start/live", "/reise/zeiten?", "/karte/tafel?", "/reise/einzeln?", "/karte/anschluesse?", "/muster/linienverlauf", "/muster/zusammenhang?", "/karte/prognosen?", "/muster/anlagen/meldungen?", "/muster/bahnsteige"} {
		if !strings.Contains(inhalt, pfad) {
			t.Errorf("kein Skript ruft %s", pfad)
		}
	}
}

func TestUmleitung(t *testing.T) {
	for _, f := range []struct{ sicht, anfrage, ziel string }{
		{"lage", "/karte", "/?sicht=lage"},
		{"lage", "/karte?zeit=2026-10-07T08:00", "/?sicht=lage&zeit=2026-10-07T08%3A00"},
		{"lage", "/karte?ansicht=erkunden&e=%7B%22k%22%3A1%7D", "/?sicht=erkunden#{\"k\":1}"},
		{"erkunden", "/erkunden", "/?sicht=erkunden"},
		{"abfrage", "/editor", "/?sicht=abfrage"},
	} {
		w := httptest.NewRecorder()
		UmleitungHandler(f.sicht).ServeHTTP(w, httptest.NewRequest("GET", f.anfrage, nil))
		if w.Code != 302 || w.Header().Get("Location") != f.ziel {
			t.Errorf("%s: %d %q, erwartet %q", f.anfrage, w.Code, w.Header().Get("Location"), f.ziel)
		}
	}
}
