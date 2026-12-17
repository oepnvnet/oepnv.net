package rekonstruktion

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/oepnvnet/server/internal/nutzung"
	"github.com/oepnvnet/server/internal/oberflaeche"
	"github.com/oepnvnet/server/internal/sperre"
)

// MitNutzung schaltet das Zählen der Nutzung ein (statistik.aktiv): Aufrufe der Startseite, geöffnete Teilen-Links,
// Abfahrtstafeln und gefragte Verbindungen am öffentlichen Port sowie die Meldungen der Seite unter
// POST /statistik/ereignis. Vor dem Start aufrufen.
func (a *Auskunft) MitNutzung(z *nutzung.Zaehler) { a.nutzung = z }

// MitSperre weist am öffentlichen Port Besucher aus den gesperrten Ländern (auskunft.sperr_laender) mit 403 ab. Vor dem Start
// aufrufen.
func (a *Auskunft) MitSperre(s *sperre.Sperre) { a.sperre = s }

// eigenerName ist der Name, unter dem die Seite aufgerufen wird; Verweise von ihm zählen nicht als Herkunft.
func eigenerName(r *http.Request) string {
	h := r.Header.Get("X-Forwarded-Host")
	if h == "" {
		h = r.Host
	}
	h = strings.ToLower(strings.TrimSpace(strings.Split(h, ",")[0]))
	if i := strings.LastIndex(h, ":"); i > 0 && !strings.Contains(h[i:], "]") {
		h = h[:i]
	}
	return h
}

// zaehlen zählt Aufrufe, die der Server selbst sieht. Roboter, Link-Vorschauen und Besucher mit „Do Not Track“ zählen
// nicht als Besucher; die Abrufe der Vorschau-Roboter eines Teilen-Links zählen für sich.
func (a *Auskunft) zaehlen(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		z := a.nutzung
		if z == nil {
			next.ServeHTTP(w, r)
			return
		}
		id, ok := z.Besucher(r)
		if ok {
			r = r.WithContext(nutzung.MitBesucher(r.Context(), id))
		}
		switch p := r.URL.Path; {
		case r.Method != http.MethodGet: // POST zählt nur die Antwortzeit unten
		case p == "/reise/einzeln":
			if ok {
				z.Zaehle(id, "reise_einzeln", "")
			}
		case oberflaeche.IstSeite(p):
			if ok {
				z.Seite(id, r, eigenerName(r))
			}
		case strings.HasPrefix(p, "/teilen/") && !strings.Contains(strings.TrimPrefix(p, "/teilen/"), "/"): // die Seite eines Teilen-Links
			if z.Roboter(r) {
				z.Zaehle("", "teilen_vorschau", "")
			} else if ok {
				z.Zaehle(id, "teilen_oeffnen", "")
			}
		case p == "/karte/tafel":
			// die Tafel lädt sich selbst nach; die Rangliste zählt deshalb verschiedene Besucher
			if n := z.Schluessel(r.URL.Query().Get("bahnhof")); ok && n != "" {
				z.Zaehle(id, "tafel", n)
			}
		}
		start, sw := time.Now(), &statusSchreiber{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		z.Antwort(r.Pattern, time.Since(start), sw.status) // r.Pattern setzt der Verteiler beim Weiterreichen
	})
}

// statusSchreiber merkt sich den Status der Antwort; Flush und Unwrap reicht er durch (die Reise sendet Abschnitte).
type statusSchreiber struct {
	http.ResponseWriter
	status int
}

func (s *statusSchreiber) WriteHeader(code int) { s.status = code; s.ResponseWriter.WriteHeader(code) }
func (s *statusSchreiber) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
func (s *statusSchreiber) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// zaehleReise zählt eine gefragte Verbindung unter den aufgelösten Namen. Nur Haltestellen erscheinen mit Namen;
// Adressen und Koordinaten zählen ohne Namen, denn sie können Orte von Personen sein.
func (a *Auskunft) zaehleReise(ctx context.Context, start, ziel Ort) {
	z, id := a.nutzung, nutzung.BesucherAus(ctx)
	if z == nil || id == "" {
		return
	}
	halt := func(o Ort) (string, bool) {
		return z.Schluessel(o.Name), o.Herkunft == "halt" || o.Herkunft == "haltestelle"
	}
	von, vok := halt(start)
	nach, nok := halt(ziel)
	if vok && nok && von != "" && nach != "" {
		z.Zaehle(id, "reise", von+" → "+nach)
	} else {
		z.Zaehle(id, "reise_adresse", "")
	}
	if vok && von != "" {
		z.Zaehle(id, "reise_start", von)
	}
	if nok && nach != "" {
		z.Zaehle(id, "reise_ziel", nach)
	}
}

// statistikEreignis nimmt eine Meldung der Seite an: {"art": "suche", "schluessel": "bahnhof|Köln Hbf"}. Erlaubt sind die
// Arten aus statistik.ereignisse. Meldungen von Robotern und von Besuchern mit „Do Not Track“ gehen ohne Fehler ins Leere.
func (a *Auskunft) statistikEreignis(w http.ResponseWriter, r *http.Request) {
	z := a.nutzung
	if z == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var m struct {
		Art        string `json:"art"`
		Schluessel string `json:"schluessel"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 2048)).Decode(&m); err != nil {
		schreibeJSON(w, http.StatusBadRequest, fehlerAntwort{"Die Meldung ist kein lesbares JSON. Sie braucht die Felder art und schluessel.", "eingabe"})
		return
	}
	if !z.Erlaubt(m.Art) {
		schreibeJSON(w, http.StatusBadRequest, fehlerAntwort{"Diese Art von Meldung gibt es nicht. Erlaubt sind die Arten aus statistik.ereignisse.", "eingabe"})
		return
	}
	name := z.Schluessel(m.Schluessel)
	if name == "" {
		schreibeJSON(w, http.StatusBadRequest, fehlerAntwort{"Die Meldung braucht einen Schlüssel mit mindestens einem Zeichen.", "eingabe"})
		return
	}
	id, ok := z.Besucher(r)
	if !ok {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if !z.Gemeldet(id) {
		schreibeJSON(w, http.StatusTooManyRequests, fehlerAntwort{"Zu viele Meldungen in kurzer Zeit. Die Seite meldet später wieder.", "zu_viele"})
		return
	}
	z.Zaehle(id, m.Art, name)
	w.WriteHeader(http.StatusNoContent)
}
