package rekonstruktion

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/pprof"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/oepnvnet/server/internal/datenbank"
	"github.com/oepnvnet/server/internal/einstellungen"
	"github.com/oepnvnet/server/internal/nutzung"
	"github.com/oepnvnet/server/internal/oberflaeche"
)

func schreibeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.Encode(v)
}

// schreibeKompakt schreibt JSON ohne Einrückung, gepackt, wenn der Aufrufer gzip annimmt (Karte).
func schreibeKompakt(w http.ResponseWriter, r *http.Request, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Add("Vary", "Accept-Encoding")
	// erst kodieren, dann senden: ein Wert, den JSON nicht kennt (etwa NaN), soll als Fehler ankommen und nicht als leere Antwort
	roh, err := json.Marshal(v)
	if err != nil {
		slog.Error("Antwort ließ sich nicht als JSON schreiben", "pfad", r.URL.Path, "fehler", err)
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(fehlerAntwort{"Die Antwort ließ sich nicht zusammenstellen (" + err.Error() + "). Später erneut versuchen; besteht das Problem weiter, das Log des Dienstes auskunft prüfen.", "intern"})
		return
	}
	roh = append(roh, '\n')
	var aus io.Writer = w
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
		gz := gzip.NewWriter(w)
		defer gz.Close()
		aus = gz
	}
	w.WriteHeader(status)
	aus.Write(roh)
}

type fehlerAntwort struct {
	Fehler string `json:"fehler"`
	Art    string `json:"art"`
}

// Handler liefert /reise, /health, /metrics, die Prüfungen unter /debug/ und alles, was auch der öffentliche Handler liefert.
func (a *Auskunft) Handler() http.Handler {
	reg := prometheus.NewRegistry()
	reg.MustRegister(collectors.NewGoCollector())
	datenbank.RegistriereMetriken(reg)
	a.registriereMetriken(reg)
	if a.sperre != nil {
		a.sperre.Registriere(reg)
	}
	mux := http.NewServeMux()
	// Profiler nur am internen Port (auskunft.adresse, nach außen nicht veröffentlicht)
	mux.HandleFunc("GET /debug/pprof/", pprof.Index)
	mux.HandleFunc("GET /debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("GET /debug/pprof/heap", pprof.Handler("heap").ServeHTTP)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		z := a.Zustand()
		status := http.StatusOK
		if !z.Bereit {
			status = http.StatusServiceUnavailable
		}
		schreibeJSON(w, status, z)
	})
	mux.HandleFunc("GET /reise", a.reiseHTTP)
	mux.HandleFunc("GET /bereit", a.bereitHTTP)
	// Prüfung (nur intern): je Fahrt einer Linie an einem Tag Soll, Ist und „bedient“ je Halt, so wie die Suche sie sieht
	mux.HandleFunc("GET /debug/fahrt", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		tag, err := time.Parse(time.DateOnly, q.Get("tag"))
		if err != nil || q.Get("linie") == "" {
			schreibeJSON(w, http.StatusBadRequest, fehlerAntwort{"Parameter tag (JJJJ-MM-TT) und linie angeben, etwa /debug/fahrt?tag=2026-10-06&linie=ICE%2018&halt=Hamburg.", "eingabe"})
			return
		}
		a.mu.RLock()
		p := a.p
		a.mu.RUnlock()
		if p == nil {
			schreibeJSON(w, http.StatusServiceUnavailable, fehlerAntwort{ErrNichtBereit.Error(), "nicht_bereit"})
			return
		}
		d := DatumAus(tag)
		z, err := a.tag(r.Context(), p, d)
		if err != nil {
			schreibeJSON(w, http.StatusServiceUnavailable, fehlerAntwort{err.Error(), "nicht_bereit"})
			return
		}
		type halt struct {
			ID, Name                     string
			SollAn, SollAb, IstAn, IstAb string
			Bedient                      bool
		}
		type fahrt struct {
			ID, Linie, Ziel       string
			Ausgefallen, Echtzeit bool
			Halte                 []halt
		}
		basis := d.Basis(p.Zone)
		var soll, ist Lage
		aus := []fahrt{}
		for _, f := range p.Aktiv(d) {
			if p.Linien[p.Fahrten[f].Linie].Name != q.Get("linie") {
				continue
			}
			a0, e0 := p.Positionen(f)
			if s := q.Get("halt"); s != "" {
				trifft := false
				for _, h := range p.HaltIdx[a0:e0] {
					trifft = trifft || strings.Contains(p.Halte[h].Name, s)
				}
				if !trifft {
					continue
				}
			}
			z.Lage(p, f, basis, Soll, &soll)
			z.Lage(p, f, basis, Ist, &ist)
			x := fahrt{ID: p.Fahrten[f].ID, Linie: q.Get("linie"), Ziel: p.Fahrten[f].Ziel, Ausgefallen: ist.Ausgefallen, Echtzeit: ist.Echtzeit}
			for i, h := range p.HaltIdx[a0:e0] {
				x.Halte = append(x.Halte, halt{p.Halte[h].ID, p.Halte[h].Name, uhrzeit(p, soll.An[i]), uhrzeit(p, soll.Ab[i]), uhrzeit(p, ist.An[i]), uhrzeit(p, ist.Ab[i]), ist.Bedient[i]})
			}
			aus = append(aus, x)
		}
		schreibeJSON(w, http.StatusOK, aus)
	})
	// Prüfung (nur intern): die Halte um einen Ort, mit denen Start und Ziel einer Suche beginnen, samt Fußwegen
	mux.HandleFunc("GET /debug/zugang", func(w http.ResponseWriter, r *http.Request) {
		a.mu.RLock()
		p, n := a.p, a.n
		a.mu.RUnlock()
		if p == nil {
			schreibeJSON(w, http.StatusServiceUnavailable, fehlerAntwort{ErrNichtBereit.Error(), "nicht_bereit"})
			return
		}
		o, err := a.geo.Finde(r.Context(), r.URL.Query().Get("ort"), p, n.SucheHalt)
		if err != nil {
			schreibeJSON(w, http.StatusBadRequest, fehlerAntwort{err.Error(), "eingabe"})
			return
		}
		type fuss struct {
			ID, Name string
			Sekunden int32
		}
		type zugang struct {
			ID, Name string
			Sekunden int32
			Fuss     []fuss
		}
		aus := []zugang{}
		for _, z := range n.Zugang(o.Lat, o.Lon) {
			x := zugang{ID: p.Halte[z.Halt].ID, Name: p.Halte[z.Halt].Name, Sekunden: z.Dauer}
			for _, u := range n.Umstiege(z.Halt) {
				x.Fuss = append(x.Fuss, fuss{p.Halte[u.Halt].ID, p.Halte[u.Halt].Name, u.Dauer})
			}
			aus = append(aus, x)
		}
		schreibeJSON(w, http.StatusOK, map[string]any{"ort": o, "zugang": aus})
	})
	mux.Handle("GET /metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))
	a.seitenRouten(mux)
	for _, r := range a.intern {
		r(mux)
	}
	return misst(mux)
}

// seitenRouten: die Oberfläche und ihre Schnittstellen, intern wie öffentlich gleich. Die Oberfläche meidet /reise,
// das am internen Port die Reise als JSON liefert.
func (a *Auskunft) seitenRouten(mux *http.ServeMux) {
	// frühere Seiten führen auf die Startseite; /karte steht genau da und verdeckt /karte/… nicht
	for _, alt := range []string{"GET /editor", "GET /erkunden", "GET /karte"} {
		mux.Handle(alt, http.RedirectHandler("/", http.StatusFound))
	}
	mux.Handle("GET /entwurf/", http.RedirectHandler("/", http.StatusMovedPermanently))
	a.oberflaecheFuer().Routen(mux, http.HandlerFunc(nichtGefunden)) // Seiten, /assets/ und Dateien wie /favicon.svg
	mux.HandleFunc("GET /start/zahlen", func(w http.ResponseWriter, r *http.Request) {
		z, err := a.Startzahlen(r.Context())
		if err != nil {
			schreibeJSON(w, http.StatusServiceUnavailable, fehlerAntwort{err.Error(), "nicht_bereit"})
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		// alter_s: wie alt der Stand ist; die Seite zählt ab dort mit den Raten weiter
		schreibeKompakt(w, r, http.StatusOK, struct {
			*Startzahlen
			AlterS float64 `json:"alter_s"`
		}{z, a.jetzt().Sub(z.Stand).Seconds()})
	})
	mux.HandleFunc("POST /statistik/ereignis", a.statistikEreignis)
	mux.HandleFunc("GET /start/live", func(w http.ResponseWriter, r *http.Request) {
		st, err := a.Live(r.Context())
		if err != nil {
			schreibeJSON(w, http.StatusServiceUnavailable, fehlerAntwort{err.Error(), "nicht_bereit"})
			return
		}
		// alle Besucher sehen dieselbe Messung: ein Zwischenspeicher davor darf sie bis zur nächsten weitergeben
		w.Header().Set("Cache-Control", fmt.Sprintf("public, max-age=%d", max(1, int(a.e.LiveTakt.D().Seconds()))))
		schreibeKompakt(w, r, http.StatusOK, st)
	})
	mux.HandleFunc("GET /reise/zeiten", a.reisezeitenHTTP)
	mux.HandleFunc("GET /reise/einzeln", a.reiseHTTP)
	mux.HandleFunc("GET /karte/tafel", a.tafelHTTP)
	mux.HandleFunc("GET /karte/anschluesse", a.anschluesseHTTP)
	mux.HandleFunc("GET /karte/prognosen", func(w http.ResponseWriter, r *http.Request) {
		ant, err := a.Prognosen(r.Context(), r.URL.Query().Get("tag"))
		var ein EingabeFehler
		switch {
		case err == nil:
			schreibeKompakt(w, r, http.StatusOK, ant)
		case errors.As(err, &ein):
			schreibeJSON(w, http.StatusBadRequest, fehlerAntwort{err.Error(), "eingabe"})
		case errors.Is(err, ErrNichtBereit):
			schreibeJSON(w, http.StatusServiceUnavailable, fehlerAntwort{err.Error(), "nicht_bereit"})
		case errors.Is(err, context.Canceled):
			schreibeJSON(w, http.StatusServiceUnavailable, fehlerAntwort{"Die Anfrage wurde beendet, bevor die Prognosen geprüft waren. Erneut laden.", "beendet"})
		default:
			a.log.Error("Güte der Prognosen fehlgeschlagen", "fehler", err)
			schreibeJSON(w, http.StatusInternalServerError, fehlerAntwort{"Die Prognosen ließen sich nicht prüfen: " + err.Error() + " Später erneut versuchen.", "intern"})
		}
	})
	a.kartenRouten(mux)
	for _, r := range a.zusatz {
		r(mux)
	}
}

// MitOberflaeche setzt die Oberfläche mit den Einstellungen des Editors (Name, Titel, Adresse). Vor dem Start aufrufen;
// ohne gelten die Vorgaben des Editors und der Ordner aus auskunft.oberflaeche_ordner.
func (a *Auskunft) MitOberflaeche(o *oberflaeche.Oberflaeche) { a.oberflaeche = o }

func (a *Auskunft) oberflaecheFuer() *oberflaeche.Oberflaeche {
	if a.oberflaeche != nil {
		return a.oberflaeche
	}
	return oberflaeche.Neu(a.e.OberflaecheOrdner, einstellungen.Vorgaben().Editor)
}

// nichtGefunden antwortet auf Adressen, die es nicht gibt, und nennt die Seiten der Oberfläche.
func nichtGefunden(w http.ResponseWriter, r *http.Request) {
	schreibeJSON(w, http.StatusNotFound, fehlerAntwort{"Diese Seite gibt es hier nicht. Die Startseite steht unter /, ein Ort unter /ort/<Name>, die Reise unter /verbindung und die Zahlen unter /zahlen.", "nicht_gefunden"})
}

// MitRouten hängt weitere Routen an Handler und OeffentlicherHandler (Abfrage-Editor). Vor dem Start aufrufen.
func (a *Auskunft) MitRouten(r func(*http.ServeMux)) { a.zusatz = append(a.zusatz, r) }

// MitInternenRouten hängt Routen nur an Handler (interner Port, auskunft.adresse). Vor dem Start aufrufen.
func (a *Auskunft) MitInternenRouten(r func(*http.ServeMux)) { a.intern = append(a.intern, r) }

// OeffentlicherHandler liefert die Oberfläche und ihre Schnittstellen, mit Sicherheitsköpfen. /reise, /health und
// /metrics bleiben dem internen Handler vorbehalten.
func (a *Auskunft) OeffentlicherHandler() http.Handler {
	mux := http.NewServeMux()
	a.seitenRouten(mux)
	mux.HandleFunc("GET /bereit", a.bereitHTTP) // für die Gesundheitsprüfung des vorgeschalteten Proxys
	mux.HandleFunc("/", nichtGefunden)
	var gezaehlt http.Handler = a.zaehlen(misst(mux))
	if a.sperre != nil {
		gezaehlt = a.sperre.Handler(gezaehlt) // vor der Zählung: abgewiesene Anfragen zählen nicht als Besuch
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		k := w.Header()
		k.Set("X-Content-Type-Options", "nosniff")
		k.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		k.Set("X-Frame-Options", "SAMEORIGIN")
		k.Set("Permissions-Policy", "geolocation=(), camera=(), microphone=()")
		k.Set("Content-Security-Policy", a.e.OeffentlichCSP)
		gezaehlt.ServeHTTP(w, r)
	})
}

// reisezeitenHTTP beantwortet GET /reise/zeiten?von=&nach=&von_h=&bis_h=&tage=. Mit fortschritt=1 kommt die
// Antwort als NDJSON: je Schritt {"schritt": "…"}, zuletzt {"ergebnis": …} oder {"fehler": …, "art": …}.
func (a *Auskunft) reisezeitenHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("von") == "" || q.Get("nach") == "" {
		schreibeJSON(w, http.StatusBadRequest, fehlerAntwort{"Start und Ziel angeben, etwa /reise/zeiten?von=L%C3%BCbeck%20Hbf&nach=M%C3%BCnchen%20Hbf.", "eingabe"})
		return
	}
	stunde := func(name string, vorgabe int) (int, error) {
		if q.Get(name) == "" {
			return vorgabe, nil
		}
		h, err := strconv.Atoi(q.Get(name))
		if err != nil {
			return 0, fmt.Errorf("%s=%q ist keine ganze Stunde. Eine Zahl von 0 bis 24 angeben.", name, q.Get(name))
		}
		return h, nil
	}
	vonH, err1 := stunde("von_h", a.e.ReiseZeitenVonStunde)
	bisH, err2 := stunde("bis_h", a.e.ReiseZeitenBisStunde)
	if err := errors.Join(err1, err2); err != nil {
		schreibeJSON(w, http.StatusBadRequest, fehlerAntwort{err.Error(), "eingabe"})
		return
	}
	art := q.Get("tage")
	if art == "" {
		art = "alle"
	}
	x, err := a.reiseAuftragFuer(q.Get("von"), q.Get("nach"), vonH, bisH, art, q.Get("auftrag") == "", nutzung.BesucherAus(r.Context()))
	if err != nil {
		status, f := a.reiseFehler(err, q.Get("von"), q.Get("nach"))
		schreibeJSON(w, status, f)
		return
	}
	if q.Get("fortschritt") != "1" {
		ant, err := x.warte(r.Context())
		if err != nil {
			status, f := a.reiseFehler(err, q.Get("von"), q.Get("nach"))
			schreibeJSON(w, status, f)
			return
		}
		schreibeKompakt(w, r, http.StatusOK, ant)
		return
	}
	// ein Abschnitt: Zeilen ab ab=, bis der Auftrag fertig ist oder auskunft.reise_zeiten_abschnitt um ist; dann
	// {"weiter": n, "auftrag": id}, die Seite fragt mit ab=n&auftrag=id weiter
	ab := 0
	if q.Get("auftrag") == x.id {
		ab, _ = strconv.Atoi(q.Get("ab"))
	}
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	fl, _ := w.(http.Flusher)
	frist := time.NewTimer(a.e.ReiseZeitenAbschnitt.D())
	defer frist.Stop()
	for {
		zeilen, fertig, neu := x.stand(ab)
		for _, z := range zeilen {
			w.Write(z)
			w.Write([]byte("\n"))
		}
		ab += len(zeilen)
		if fl != nil {
			fl.Flush()
		}
		if fertig {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-frist.C:
			json.NewEncoder(w).Encode(map[string]any{"weiter": ab, "auftrag": x.id})
			return
		case <-neu:
		}
	}
}

// tafelHTTP beantwortet GET /karte/tafel?bahnhof=&art=ab|an&zeit=&wissen=; zeit leer: jetzt.
func (a *Auskunft) tafelHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("bahnhof") == "" {
		schreibeJSON(w, http.StatusBadRequest, fehlerAntwort{"Einen Bahnhof angeben, etwa /karte/tafel?bahnhof=Hamburg%20Hbf.", "eingabe"})
		return
	}
	t := a.jetzt()
	if s := q.Get("zeit"); s != "" {
		var err error
		if t, err = a.ParseZeit(s); err != nil {
			schreibeJSON(w, http.StatusBadRequest, fehlerAntwort{err.Error(), "eingabe"})
			return
		}
	}
	art := q.Get("art")
	if art == "" {
		art = "ab"
	}
	var verkehr map[string]bool
	if q.Get("verkehr") != "" {
		verkehr = verkehrAus(q.Get("verkehr"))
	}
	tafel, err := a.Bahntafel(r.Context(), q.Get("bahnhof"), t, art, q.Get("wissen"), verkehr)
	var ein EingabeFehler
	switch {
	case err == nil:
		w.Header().Set("Cache-Control", "no-cache")
		schreibeKompakt(w, r, http.StatusOK, tafel)
	case errors.As(err, &ein):
		schreibeJSON(w, http.StatusBadRequest, fehlerAntwort{err.Error(), "eingabe"})
	case errors.Is(err, ErrNichtBereit):
		schreibeJSON(w, http.StatusServiceUnavailable, fehlerAntwort{err.Error(), "nicht_bereit"})
	case errors.Is(err, context.Canceled):
		schreibeJSON(w, http.StatusServiceUnavailable, fehlerAntwort{"Die Anfrage wurde beendet, bevor die Tafel fertig war. Erneut laden; die Echtzeit lädt im Hintergrund weiter.", "beendet"})
	default:
		a.log.Error("Bahntafel fehlgeschlagen", "bahnhof", q.Get("bahnhof"), "fehler", err)
		schreibeJSON(w, http.StatusInternalServerError, fehlerAntwort{"Die Tafel ließ sich nicht zusammenstellen: " + err.Error() + " Später erneut versuchen; besteht das Problem weiter, das Log des Dienstes auskunft prüfen.", "intern"})
	}
}

// reiseHTTP beantwortet eine einzelne Reise: GET /reise (intern) und GET /reise/einzeln (öffentlich, Sicht Reise).
func (a *Auskunft) reiseHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("von") == "" || q.Get("nach") == "" || q.Get("ab") == "" {
		schreibeJSON(w, http.StatusBadRequest, fehlerAntwort{"Parameter von, nach und ab angeben, etwa /reise?von=Kassel%20Hbf&nach=G%C3%B6ttingen&ab=2026-10-06%2008:00.", "eingabe"})
		return
	}
	ab, err := a.ParseZeit(q.Get("ab"))
	if err != nil {
		schreibeJSON(w, http.StatusBadRequest, fehlerAntwort{err.Error(), "eingabe"})
		return
	}
	ant, err := a.Reise(r.Context(), q.Get("von"), q.Get("nach"), ab)
	var ein EingabeFehler
	switch {
	case err == nil:
		schreibeJSON(w, http.StatusOK, ant)
	case errors.Is(err, ErrNichtBereit):
		schreibeJSON(w, http.StatusServiceUnavailable, fehlerAntwort{err.Error(), "nicht_bereit"})
	case errors.As(err, &ein):
		schreibeJSON(w, http.StatusBadRequest, fehlerAntwort{err.Error(), "eingabe"})
	case errors.Is(err, context.Canceled):
		a.log.Info("Reiseanfrage beendet, bevor die Antwort fertig war", "grund", err)
		schreibeJSON(w, http.StatusServiceUnavailable, fehlerAntwort{"Die Anfrage wurde beendet, bevor die Reise berechnet war. Erneut anfragen; die Echtzeit lädt im Hintergrund weiter.", "beendet"})
	default:
		a.log.Error("Reiseanfrage fehlgeschlagen", "von", q.Get("von"), "nach", q.Get("nach"), "ab", q.Get("ab"), "fehler", err)
		schreibeJSON(w, http.StatusInternalServerError, fehlerAntwort{"Die Anfrage ließ sich nicht beantworten: " + err.Error() + " Später erneut versuchen; besteht das Problem weiter, das Log des Dienstes auskunft prüfen.", "intern"})
	}
}

// bereitHTTP beantwortet GET /bereit: 200, sobald Fahrplan und die Tage für „jetzt“ im Speicher liegen, sonst 503 mit
// dem, was noch fehlt. Ein neuer Dienst bekommt Besucher erst danach (siehe docs/betrieb.md, „Aktualisieren ohne
// Unterbrechung“).
func (a *Auskunft) bereitHTTP(w http.ResponseWriter, r *http.Request) {
	fehlt := a.Fehlt()
	w.Header().Set("Cache-Control", "no-store")
	status := http.StatusOK
	if len(fehlt) > 0 {
		status = http.StatusServiceUnavailable
	}
	schreibeJSON(w, status, map[string]any{"bereit": len(fehlt) == 0, "fehlt": fehlt})
}

// anschluesseHTTP beantwortet GET /karte/anschluesse?bahnhof=&von=&bis= (Tage JJJJ-MM-TT).
func (a *Auskunft) anschluesseHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("bahnhof") == "" || q.Get("von") == "" {
		schreibeJSON(w, http.StatusBadRequest, fehlerAntwort{"Bahnhof und Tag angeben, etwa /karte/anschluesse?bahnhof=Hannover%20Hbf&von=2026-10-09.", "eingabe"})
		return
	}
	bis := q.Get("bis")
	if bis == "" {
		bis = q.Get("von")
	}
	ant, err := a.Anschluesse(r.Context(), q.Get("bahnhof"), q.Get("von"), bis)
	var ein EingabeFehler
	switch {
	case err == nil:
		schreibeKompakt(w, r, http.StatusOK, ant)
	case errors.As(err, &ein):
		schreibeJSON(w, http.StatusBadRequest, fehlerAntwort{err.Error(), "eingabe"})
	case errors.Is(err, ErrNichtBereit):
		schreibeJSON(w, http.StatusServiceUnavailable, fehlerAntwort{err.Error(), "nicht_bereit"})
	case errors.Is(err, context.Canceled):
		schreibeJSON(w, http.StatusServiceUnavailable, fehlerAntwort{"Die Anfrage wurde beendet, bevor die Umstiege ausgewertet waren. Erneut laden; die Echtzeit lädt im Hintergrund weiter.", "beendet"})
	default:
		a.log.Error("Anschlüsse fehlgeschlagen", "bahnhof", q.Get("bahnhof"), "fehler", err)
		schreibeJSON(w, http.StatusInternalServerError, fehlerAntwort{"Die Umstiege ließen sich nicht auswerten: " + err.Error() + " Später erneut versuchen; besteht das Problem weiter, das Log des Dienstes auskunft prüfen.", "intern"})
	}
}
