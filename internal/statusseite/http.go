package statusseite

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// platzhalter in index.html der Seite: hier setzt der Dienst den Stand als JSON ein, damit die Seite ohne zweite
// Anfrage und ohne Flackern zeichnet
const platzhalter = "<!--stand-->"

// Handler liefert die Seite (aus ordner, dem Ergebnis von vite build), /status.json und /gesund. Sonst nichts:
// keine Verzeichnisse, keine Weiterleitung an Prometheus, kein Protokoll der Besucher.
func (d *Dienst) Handler(ordner string) (http.Handler, error) {
	vorlage, err := os.ReadFile(filepath.Join(ordner, "index.html"))
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /gesund", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("GET /status.json", func(w http.ResponseWriter, r *http.Request) {
		inhalt, etag := d.Antwort()
		liefere(w, r, "application/json; charset=utf-8", inhalt, etag)
	})
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		inhalt, etag := d.Antwort()
		// json.Marshal schreibt <, > und & als < usw., der Inhalt kann das Script-Element nicht verlassen
		seite := bytes.Replace(vorlage, []byte(platzhalter),
			append(append([]byte(`<script id="stand" type="application/json">`), inhalt...), "</script>"...), 1)
		liefere(w, r, "text/html; charset=utf-8", seite, strings.TrimSuffix(etag, `"`)+`-s"`)
	})
	dateien := http.FileServer(http.Dir(ordner))
	mux.HandleFunc("GET /assets/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		// Vite setzt einen Hash in den Namen; der Inhalt einer Adresse ändert sich nie
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		dateien.ServeHTTP(w, r)
	})
	klein := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=86400")
		dateien.ServeHTTP(w, r)
	}
	mux.HandleFunc("GET /favicon.svg", klein)
	mux.HandleFunc("GET /modus.js", klein)
	return sicher(mux), nil
}

// liefere schreibt eine Antwort, die Zwischenspeicher 30 Sekunden halten dürfen (so oft misst der Dienst).
func liefere(w http.ResponseWriter, r *http.Request, art string, inhalt []byte, etag string) {
	if len(inhalt) == 0 {
		http.Error(w, "Die Statusseite startet gerade.", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=30")
	w.Header().Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", art)
	w.Write(inhalt)
}

// sicher setzt Köpfe, die fremde Skripte, Rahmen und Verweise ausschließen. style-src erlaubt Inline-Stile, weil die
// Bausteine Maße als style-Attribut setzen.
func sicher(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		k := w.Header()
		k.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; "+
			"connect-src 'self'; font-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		k.Set("X-Content-Type-Options", "nosniff")
		k.Set("Referrer-Policy", "no-referrer")
		k.Set("Permissions-Policy", "interest-cohort=()")
		h.ServeHTTP(w, r)
	})
}
