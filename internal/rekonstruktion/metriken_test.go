package rekonstruktion

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

// routenReihenJe liefert je Wert des Labels route die Zahl der gemessenen Anfragen.
func routenReihenJe(t *testing.T) map[string]uint64 {
	t.Helper()
	reg := prometheus.NewRegistry()
	reg.MustRegister(metrikAnfrageDauer)
	fam, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	je := map[string]uint64{}
	for _, f := range fam {
		for _, m := range f.GetMetric() {
			for _, l := range m.GetLabel() {
				if l.GetName() == "route" {
					je[l.GetValue()] += m.GetHistogram().GetSampleCount()
				}
			}
		}
	}
	return je
}

// Fremde Pfade landen alle in route="unbekannt": Scanner und Tippfehler dürfen keine neuen Reihen anlegen.
func TestRouteAusMusterNichtAusPfad(t *testing.T) {
	metrikAnfrageDauer.Reset()
	metrikAntwortGroesse.Reset()
	routenJe.Clear()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /karte/tafel", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("{}")) })
	mux.HandleFunc("GET /ort/{name}", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("{}")) })
	h := misst(mux)
	for _, pfad := range []string{"/karte/tafel", "/ort/Kassel", "/ort/G%C3%B6ttingen", "/wp-login.php", "/.env", "/a/b/c?x=1"} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, pfad, nil))
	}
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/karte/tafel", nil)) // 405, ohne Muster
	je := routenReihenJe(t)
	erwartet := map[string]uint64{"GET /karte/tafel": 1, "GET /ort/{name}": 2, routeUnbekannt: 4}
	if len(je) != len(erwartet) {
		t.Fatalf("Reihen je Route %v, erwartet %v", je, erwartet)
	}
	for r, n := range erwartet {
		if je[r] != n {
			t.Fatalf("Route %q: %d Anfragen, erwartet %d (alle: %v)", r, je[r], n, je)
		}
	}
}

// Die Hülle reicht Flush weiter: /reise/zeiten schreibt NDJSON abschnittsweise.
func TestMessSchreiberReichtFlushWeiter(t *testing.T) {
	mux := http.NewServeMux()
	geflusht := false
	mux.HandleFunc("GET /x", func(w http.ResponseWriter, r *http.Request) {
		f, ok := w.(http.Flusher)
		if ok {
			f.Flush()
			geflusht = true
		}
	})
	rec := httptest.NewRecorder()
	misst(mux).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
	if !geflusht || !rec.Flushed {
		t.Fatalf("Flush kam nicht an: Flusher %v, Recorder %v", geflusht, rec.Flushed)
	}
}
