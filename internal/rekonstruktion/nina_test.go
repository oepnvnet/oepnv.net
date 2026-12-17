package rekonstruktion

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func ninaTestServer(t *testing.T, version *atomic.Int32, flaechenAbrufe *atomic.Int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/mowas/mapData.json":
			fmt.Fprintf(w, `[{"id":"mow.1","version":%d,"startDate":"2026-10-06T10:00:00+02:00","severity":"Minor","type":"Alert","i18nTitle":{"de":"Trinkwasser"}},
				{"id":"mow.2","version":1,"severity":"Severe","i18nTitle":{"de":"Brand"}}]`, version.Load())
		case r.URL.Path == "/api/dwd/mapData.json":
			fmt.Fprint(w, `[{"id":"dwd.1","version":3,"severity":"Moderate","i18nTitle":{"de":"Gewitter"}}]`)
		case r.URL.Path == "/api/lhp/mapData.json":
			http.Error(w, "kaputt", http.StatusInternalServerError)
		case strings.HasPrefix(r.URL.Path, "/api/warnings/"):
			flaechenAbrufe.Add(1)
			fmt.Fprint(w, `{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Polygon","coordinates":[[[9,51],[9.1,51],[9.1,51.1],[9,51]]]},"properties":{}}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestNina(t *testing.T) {
	var version, abrufe atomic.Int32
	version.Store(1)
	srv := ninaTestServer(t, &version, &abrufe)
	defer srv.Close()
	n := NeueNina(srv.URL+"/api/", []string{"mowas", "dwd", "lhp"}, 10*time.Minute, 2, "test", time.Second)
	t0 := time.Date(2026, 10, 6, 12, 0, 0, 0, time.UTC)
	st, err := n.Stand(context.Background(), t0)
	if err != nil {
		t.Fatal(err)
	}
	if st.Anzahl != 2 || st.Gesamt != 3 || abrufe.Load() != 2 {
		t.Fatalf("Grenze 2 aus 3 erwartet, Flächen 2: %+v, Abrufe %d", st, abrufe.Load())
	}
	if len(st.Hinweise) != 2 || !strings.Contains(strings.Join(st.Hinweise, " "), "lhp") {
		t.Fatalf("Hinweise zu lhp und Grenze erwartet: %v", st.Hinweise)
	}
	fs := st.Warnungen["features"].([]any)
	p := fs[0].(map[string]any)["properties"].(map[string]any)
	if len(fs) != 2 || p["titel"] != "Trinkwasser" || p["quelle"] != "mowas" || p["schwere"] != "Minor" {
		t.Fatalf("Merkmale: %v", fs)
	}
	// innerhalb des Abstands aus dem Zwischenspeicher
	n.Stand(context.Background(), t0.Add(5*time.Minute))
	if abrufe.Load() != 2 {
		t.Fatalf("Zwischenspeicher wirkt nicht: %d Abrufe", abrufe.Load())
	}
	// neue Version: nur diese Fläche neu
	version.Store(2)
	n.Stand(context.Background(), t0.Add(11*time.Minute))
	if abrufe.Load() != 3 {
		t.Fatalf("nur die geänderte Fläche neu erwartet: %d Abrufe", abrufe.Load())
	}
	// anderer Abstand als die Vorgabe
	n.Abstand = time.Minute
	n.Stand(context.Background(), t0.Add(12*time.Minute+time.Second))
	if abrufe.Load() != 3 {
		t.Fatalf("unveränderte Flächen dürfen nicht neu geholt werden: %d", abrufe.Load())
	}
}

func TestNinaNichtErreichbar(t *testing.T) {
	n := NeueNina("http://127.0.0.1:1", []string{"mowas"}, time.Minute, 10, "test", 200*time.Millisecond)
	if _, err := n.Stand(context.Background(), time.Now()); err == nil || !strings.Contains(err.Error(), "NINA") {
		t.Fatalf("verständlicher Fehler erwartet: %v", err)
	}
}

type baustellenQuelle struct {
	*testQuelle
	filter Baustellenfilter
}

func (q *baustellenQuelle) Baustellen(_ context.Context, f Baustellenfilter) ([]Baustelle, int, error) {
	q.filter = f
	alle := []Baustelle{
		{Dienst: "closure", Kennung: "s1", Titel: "A7 Vollsperrung", Lat: 51.3, Lon: 9.45, Gesperrt: true, Seit: f.T},
		{Dienst: "roadworks", Kennung: "b1", Titel: "A44 Baustelle", Lat: 51.35, Lon: 9.5, Seit: f.T},
	}
	if f.Linien {
		alle[0].Geometrie = kuerzeLinie(`{"type":"LineString","coordinates":[[9.4500001,51.3],[9.46,51.31]]}`)
	}
	if f.Text {
		alle[0].Text = "Vollsperrung wegen Brückenarbeiten"
	}
	var aus []Baustelle
	for _, b := range alle {
		if f.Kennung == "" || f.Kennung == b.Kennung {
			aus = append(aus, b)
		}
	}
	return aus[:min(len(aus), f.Grenze)], len(aus), nil
}

func TestBaustellenHTTP(t *testing.T) {
	a := testAuskunft(t)
	srv := httptest.NewServer(a.Handler())
	defer srv.Close()
	var ohne map[string]any
	r, _ := srv.Client().Get(srv.URL + "/karte/baustellen")
	json.NewDecoder(r.Body).Decode(&ohne)
	r.Body.Close()
	if r.StatusCode != 200 || ohne["hinweis"] == nil {
		t.Fatalf("ohne Aufzeichnung Hinweis erwartet: %d %v", r.StatusCode, ohne)
	}

	bq := &baustellenQuelle{testQuelle: a.q.(*testQuelle)}
	a.q = bq
	a.e.BaustellenDienste = []string{"closure"}
	hole := func(pfad string) (int, map[string]any) {
		var b map[string]any
		r, _ := srv.Client().Get(srv.URL + pfad)
		json.NewDecoder(r.Body).Decode(&b)
		r.Body.Close()
		return r.StatusCode, b
	}
	// Übersicht: nur Punkte, ohne Text
	s, b := hole("/karte/baustellen?zeit=2026-10-06%2008:15&rahmen=9,51,10,52")
	fs := b["baustellen"].(map[string]any)["features"].([]any)
	if s != 200 || len(fs) != 2 || b["anzahl"].(float64) != 2 || bq.filter.Text || bq.filter.Linien {
		t.Fatalf("zwei Punkte ohne Text und Linie erwartet: %d %v %+v", s, b, bq.filter)
	}
	if len(bq.filter.Dienste) != 1 || bq.filter.Dienste[0] != "closure" {
		t.Fatalf("Dienste aus der Einstellung erwartet: %v", bq.filter.Dienste)
	}
	// hineingezoomt: mit Linien, Koordinaten gekürzt
	s, b = hole("/karte/baustellen?zeit=2026-10-06%2008:15&rahmen=9,51,10,52&linien=1")
	fs = b["baustellen"].(map[string]any)["features"].([]any)
	g := fs[1].(map[string]any)["geometry"].(map[string]any)
	if s != 200 || len(fs) != 3 || g["type"] != "LineString" || g["coordinates"].([]any)[0].([]any)[0].(float64) != 9.45 {
		t.Fatalf("Linie mit gekürzten Koordinaten erwartet: %d %v", s, fs)
	}
	// Einzelansicht mit Text
	s, b = hole("/karte/baustelle?id=s1&zeit=2026-10-06%2008:15")
	p := b["features"].([]any)[0].(map[string]any)["properties"].(map[string]any)
	if s != 200 || p["text"] != "Vollsperrung wegen Brückenarbeiten" || bq.filter.Kennung != "s1" {
		t.Fatalf("Einzelansicht: %d %v", s, b)
	}
	if s, b = hole("/karte/baustelle?id=gibtsnicht"); s != 404 || !strings.Contains(b["fehler"].(string), "Zeitpunkt prüfen") {
		t.Fatalf("404 mit Hinweis erwartet: %d %v", s, b)
	}
	if s, _ = hole("/karte/baustelle"); s != 400 {
		t.Fatalf("400 ohne Kennung erwartet: %d", s)
	}
	// andere Grenze als die Vorgabe
	a.e.KarteMaxObjekte = 1
	if s, b = hole("/karte/baustellen?rahmen=9,51,10,52"); s != 200 || b["anzahl"].(float64) != 1 || b["gesamt"].(float64) != 2 {
		t.Fatalf("Grenze 1: %d %v", s, b)
	}
}

// Jede öffentliche Antwort trägt Cache-Control; Text ab 1 KiB kommt gepackt, wenn der Browser gzip annimmt.
func TestOeffentlicheAntwortenMitKopfUndGepackt(t *testing.T) {
	a := testAuskunft(t)
	srv := httptest.NewServer(a.OeffentlicherHandler())
	defer srv.Close()
	gepackt := 0
	for _, pfad := range []string{"/karte/lage?zeit=2026-10-06%2008:15", "/karte/konfig", "/karte/tafel?bahnhof=Bahnhof&zeit=2026-10-06%2008:00",
		"/start/live", "/bereit", "/karte/namen?ids=A,B", "/gibt/es/nicht"} {
		req, _ := http.NewRequest("GET", srv.URL+pfad, nil)
		req.Header.Set("Accept-Encoding", "gzip")
		r, err := http.DefaultTransport.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if r.Header.Get("Cache-Control") == "" {
			t.Fatalf("%s ohne Cache-Control", pfad)
		}
		if r.Header.Get("Content-Encoding") == "gzip" {
			gepackt++
		} else if len(b) >= 1024 && strings.Contains(r.Header.Get("Content-Type"), "json") {
			t.Fatalf("%s: %d Byte JSON ungepackt", pfad, len(b))
		}
	}
	if gepackt == 0 {
		t.Fatal("keine Antwort gepackt")
	}
}

func TestNinaHTTP(t *testing.T) {
	var version, abrufe atomic.Int32
	nsrv := ninaTestServer(t, &version, &abrufe)
	defer nsrv.Close()
	a := testAuskunft(t)
	a.nina = NeueNina(nsrv.URL+"/api", []string{"mowas"}, time.Minute, 10, "test", time.Second)
	srv := httptest.NewServer(a.Handler())
	defer srv.Close()
	var w map[string]any
	r, _ := srv.Client().Get(srv.URL + "/karte/warnungen")
	json.NewDecoder(r.Body).Decode(&w)
	r.Body.Close()
	if r.StatusCode != 200 || w["anzahl"].(float64) != 2 {
		t.Fatalf("Warnungen: %d %v", r.StatusCode, w)
	}
	a.nina = NeueNina("http://127.0.0.1:1", []string{"mowas"}, time.Minute, 10, "test", 200*time.Millisecond)
	r, _ = srv.Client().Get(srv.URL + "/karte/warnungen")
	json.NewDecoder(r.Body).Decode(&w)
	r.Body.Close()
	if r.StatusCode != 502 || !strings.Contains(w["fehler"].(string), "übrigen Ebenen") {
		t.Fatalf("verständlicher Fehler erwartet: %d %v", r.StatusCode, w)
	}
}
