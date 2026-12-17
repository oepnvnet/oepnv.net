// Package editor liefert die Anwendung aus: eine Seite mit Auswahl, Karte und Ergebnis (web/app.html) und ihre
// Skripte unter /gestalt/. Die Schnittstellen stehen in den Paketen abfrage und rekonstruktion.
package editor

import (
	"embed"
	"encoding/json"
	"html"
	"io/fs"
	"net/http"
	"net/url"
	"strings"

	"github.com/oepnvnet/server/internal/einstellungen"
)

//go:embed web/app.html
var anwendung []byte

// StartHandler liefert die Anwendung: Normalansicht und Expertenmodus in einer Seite. Name, Titel, Beschreibung und
// Adresse für Suchmaschinen und Vorschauen kommen aus editor.ansicht_name und editor.seo_*.
func StartHandler(e einstellungen.Editor) http.Handler {
	seite := startseite(e)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(seite)
	})
}

// startseite setzt die Platzhalter %%…%% in app.html: Text maskiert für HTML, die strukturierten Daten als JSON
// (json.Marshal maskiert <, > und &, damit bleibt der Block im Skript-Element).
func startseite(e einstellungen.Editor) []byte {
	struktur, _ := json.Marshal(map[string]any{
		"@context": "https://schema.org", "@type": "WebApplication", "name": e.AnsichtName, "url": e.SeoAdresse + "/",
		"description": e.SeoBeschreibung, "applicationCategory": "TravelApplication", "operatingSystem": "Web", "inLanguage": "de",
		"isAccessibleForFree": true, "image": e.SeoAdresse + "/vorschau.png",
	})
	return []byte(strings.NewReplacer(
		"%%NAME%%", html.EscapeString(e.AnsichtName),
		"%%TITEL%%", html.EscapeString(e.AnsichtName+": "+e.SeoTitel),
		"%%BESCHREIBUNG%%", html.EscapeString(e.SeoBeschreibung),
		"%%ADRESSE%%", html.EscapeString(e.SeoAdresse),
		"%%QUELLCODE%%", html.EscapeString(e.QuellcodeURL),
		"%%STRUKTUR%%", string(struktur),
	).Replace(string(anwendung)))
}

//go:embed web/gestalt
var gestalt embed.FS

// GestaltHandler liefert Stil und Skripte der Anwendung unter /gestalt/.
func GestaltHandler() http.Handler {
	sub, _ := fs.Sub(gestalt, "web/gestalt")
	datei := http.StripPrefix("/gestalt/", http.FileServer(http.FS(sub)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		datei.ServeHTTP(w, r)
	})
}

// UmleitungHandler führt eine frühere Seite (/karte, /erkunden, /editor) in die Anwendung, in die passende Sicht.
// Der Browser behält den Anker (#…) der alten Adresse; die Anwendung liest die früheren Formen. Die Karte gab
// ihren Zustand als ?zeit= und ?ansicht=&e= weiter.
func UmleitungHandler(sicht string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		alt := r.URL.Query()
		q := url.Values{}
		q.Set("sicht", sicht)
		switch alt.Get("ansicht") {
		case "erkunden":
			q.Set("sicht", "erkunden")
		case "abfrage":
			q.Set("sicht", "abfrage")
		}
		if z := alt.Get("zeit"); z != "" {
			q.Set("zeit", z)
		}
		ziel := "/?" + q.Encode()
		if e := alt.Get("e"); e != "" {
			ziel += "#" + e
		}
		http.Redirect(w, r, ziel, http.StatusFound)
	})
}

// EntwurfHandler leitet die früheren Entwürfe unter /entwurf/ auf die Anwendung um.
func EntwurfHandler() http.Handler {
	return http.RedirectHandler("/", http.StatusMovedPermanently)
}
