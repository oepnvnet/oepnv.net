package rekonstruktion

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestGeo(t *testing.T) {
	p := testPlan(t)
	var anfrage string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		anfrage = r.URL.RawQuery + " " + r.UserAgent()
		switch r.URL.Query().Get("q") {
		case "Kassel Hbf":
			w.Write([]byte(`{"features":[{"geometry":{"coordinates":[9.4891,51.3184]},"properties":{"name":"Kassel Hauptbahnhof","street":"Rainer-Dierichs-Platz","housenumber":"1","postcode":"34117","city":"Kassel"}}]}`))
		case "kaputt":
			w.WriteHeader(http.StatusBadGateway)
		default:
			w.Write([]byte(`{"features":[]}`))
		}
	}))
	defer srv.Close()
	g := NeueGeo(srv.URL, "lang=de&limit=1", "test/1", time.Second)
	ctx := context.Background()
	o, err := g.Finde(ctx, "Kassel Hbf", p, nil)
	if err != nil || o.Lat != 51.3184 || o.Name != "Kassel Hauptbahnhof, Rainer-Dierichs-Platz 1, 34117 Kassel" || !strings.Contains(anfrage, "lang=de") || !strings.HasSuffix(anfrage, "test/1") {
		t.Fatalf("Photon: %+v %v %q", o, err, anfrage)
	}
	if o, err := g.Finde(ctx, "51.1, 13.2", p, nil); err != nil || o.Lon != 13.2 || o.Herkunft != "koordinate" {
		t.Fatalf("Koordinate: %+v %v", o, err)
	}
	if o, err := g.Finde(ctx, "halt:B1", p, nil); err != nil || o.Halt != p.HaltNach["B1"] || o.Name != "Bahnhof Gleis 1" {
		t.Fatalf("Halt: %+v %v", o, err)
	}
	for text, teil := range map[string]string{"halt:XX": "unbekannt", "95,10": "außerhalb", "Nirgendwo": "nicht gefunden", "kaputt": "Status 502", "": "Ort fehlt"} {
		if _, err := g.Finde(ctx, text, p, nil); err == nil || !strings.Contains(err.Error(), teil) {
			t.Errorf("%q: %v", text, err)
		}
	}
}

func TestSucheHalt(t *testing.T) {
	p := testPlan(t)
	n := NeuesNetz(p, testEinstellungen())
	for text, id := range map[string]string{"Christusplatz": "C", "christ": "C", "Bahnhof Gleis 2": "B2", "Dorf Bf": "D", "Ecke": "E"} {
		if h, ok := n.SucheHalt(text); !ok || p.Halte[h].ID != id {
			t.Errorf("%q: %v %v", text, h, ok)
		}
	}
	if h, ok := n.SucheHalt("Bahnhof"); ok {
		t.Errorf("nur Bahnhof ist zu unbestimmt: %v", p.Halte[h].ID)
	}
	if _, ok := n.SucheHalt("Zoo"); ok {
		t.Error("Zoo gibt es nicht")
	}
	// Namenssuche vor Photon, Adressen mit Ziffern gehen an Photon
	g := NeueGeo("http://127.0.0.1:1", "", "test", time.Second)
	if o, err := g.Finde(context.Background(), "Christusplatz", p, n.SucheHalt); err != nil || o.Herkunft != "haltestelle" || o.Name != "Christusplatz" {
		t.Fatalf("Namenssuche: %+v %v", o, err)
	}
	if _, err := g.Finde(context.Background(), "Christusplatz 3", p, n.SucheHalt); err == nil || !strings.Contains(err.Error(), "nicht erreichbar") {
		t.Fatalf("Adresse geht an Photon: %v", err)
	}
}

func TestSucheHauptbahnhof(t *testing.T) {
	p := testPlan(t)
	p.Halte = append(p.Halte, Halt{ID: "PC", Name: "Potsdam, Charlottenhof Bhf", Lat: 52.39, Lon: 13.03, Station: -1}, Halt{ID: "PH", Name: "S Potsdam Hauptbahnhof", Lat: 52.39, Lon: 13.06, Station: -1})
	p.FuegeFahrt(Fahrt{ID: "FP", Linie: 0, Kalender: 0}, []int32{7, 8}, []uint32{1, 2}, []int32{uhr(9, 0), uhr(9, 5)}, []int32{uhr(9, 0), uhr(9, 5)})
	n := NeuesNetz(p, testEinstellungen())
	for text, id := range map[string]string{"Potsdam Hbf": "PH", "Potsdam Hauptbahnhof": "PH", "Charlottenhof Bhf": "PC", "Potsdam Charlottenhof": "PC"} {
		if h, ok := n.SucheHalt(text); !ok || p.Halte[h].ID != id {
			t.Errorf("%q → %v", text, p.Halte[h].ID)
		}
	}
}

// Der VVS nennt den Stuttgarter Hauptbahnhof nur „Hauptbahnhof“. Mit den Gemeinden findet „Stuttgart Hbf“ ihn statt
// „Stadtwerke Stuttgart“; die Stadt im Namen gilt weiter vor der Gemeinde.
func TestSucheHaltMitGemeinde(t *testing.T) {
	p := testPlan(t)
	n0 := len(p.Halte)
	p.Halte = append(p.Halte, Halt{ID: "SH", Name: "Hauptbahnhof", Lat: 48.785, Lon: 9.183, Station: -1},
		Halt{ID: "SW", Name: "Stadtwerke Stuttgart", Lat: 48.767, Lon: 9.249, Station: -1},
		Halt{ID: "UH", Name: "Ulm Hauptbahnhof", Lat: 48.399, Lon: 9.983, Station: -1},
		Halt{ID: "UK", Name: "Hauptbahnhof (A.-Klett-Platz)", Lat: 48.783, Lon: 9.181, Station: -1})
	p.FuegeFahrt(Fahrt{ID: "RE5", Linie: 0, Kalender: 0}, []int32{int32(n0), int32(n0 + 2)}, []uint32{1, 2}, []int32{uhr(9, 0), uhr(10, 0)}, []int32{uhr(9, 0), uhr(10, 0)})
	p.FuegeFahrt(Fahrt{ID: "Bus", Linie: 3, Kalender: 0}, []int32{int32(n0 + 1), int32(n0 + 3)}, []uint32{1, 2}, []int32{uhr(9, 0), uhr(9, 20)}, []int32{uhr(9, 0), uhr(9, 20)})
	n := NeuesNetz(p, testEinstellungen())
	if h, _ := n.SucheHalt("Stuttgart Hbf"); p.Halte[h].ID != "SW" {
		t.Fatalf("ohne Gemeinden nur nach Namen: %q", p.Halte[h].Name)
	}
	n.gemeinde = func(lat, lon float64) (string, bool) {
		if lat > 48.7 && lat < 48.9 {
			return "Stuttgart", true
		}
		return "Ulm", true
	}
	for text, id := range map[string]string{"Stuttgart Hbf": "SH", "Stuttgart Hauptbahnhof": "SH", "Stuttgart": "SH", "Ulm Hbf": "UH", "Ulm": "UH",
		"Stadtwerke Stuttgart": "SW", "Stadtwerke": "SW", "Christusplatz": "C"} {
		if h, ok := n.SucheHalt(text); !ok || p.Halte[h].ID != id {
			t.Errorf("%q → %q, erwartet %s", text, p.Halte[h].Name, id)
		}
	}
}
