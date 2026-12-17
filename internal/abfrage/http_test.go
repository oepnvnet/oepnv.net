package abfrage

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/oepnvnet/server/internal/einstellungen"
	"github.com/oepnvnet/server/internal/frische"
)

func TestEditorHTTP(t *testing.T) {
	e := einstellungen.Vorgaben().Editor
	v, _ := LadeVerzeichnis(e, vorgabeGattungen)
	l := &testLeser{zeilen: &testZeilen{daten: [][]any{{"2026-10-06", "2026-10-07"}}}}
	d := NeuerDienst(v, l, e)
	mux := frische.NeuerMux(frische.Lebensdauern{})
	d.Routen(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	r, _ := http.Get(srv.URL + "/editor/verzeichnis")
	var vz map[string]any
	json.NewDecoder(r.Body).Decode(&vz)
	r.Body.Close()
	if r.StatusCode != 200 || vz["vorlagen"] == nil || vz["datenstand"].(map[string]any)["von"] != "2026-10-06" {
		t.Fatalf("Verzeichnis: %d %v", r.StatusCode, vz)
	}
	if strings.Contains(fmt.Sprint(vz), "countIf") {
		t.Fatal("SQL-Ausdrücke gehören nicht ins Verzeichnis der Seite")
	}
	r, _ = http.Post(srv.URL+"/editor/abfrage", "application/json", strings.NewReader(`{"kennzahl":"geheim"}`))
	var f map[string]string
	json.NewDecoder(r.Body).Decode(&f)
	r.Body.Close()
	if r.StatusCode != 400 || f["art"] != "eingabe" || !strings.Contains(f["fehler"], "Kennzahl") {
		t.Fatalf("Eingabefehler: %d %v", r.StatusCode, f)
	}
	r, _ = http.Post(srv.URL+"/editor/abfrage", "application/json", strings.NewReader(`kein json`))
	json.NewDecoder(r.Body).Decode(&f)
	r.Body.Close()
	if r.StatusCode != 400 || !strings.Contains(f["fehler"], "kein lesbares JSON") {
		t.Fatalf("kaputtes JSON: %d %v", r.StatusCode, f)
	}
	r, _ = http.Post(srv.URL+"/editor/werte", "application/json", strings.NewReader(`{"dimension":"werktag","suche":"end","frage":{}}`))
	var w map[string][]Wert
	json.NewDecoder(r.Body).Decode(&w)
	r.Body.Close()
	if r.StatusCode != 200 || len(w["werte"]) != 1 || w["werte"][0].Wert != "Wochenende" {
		t.Fatalf("Werte: %d %v", r.StatusCode, w)
	}
}

// Die Anwendung liest ihre Schwellen und Zahlen aus dem Verzeichnis; geänderte Einstellungen kommen dort an.
func TestVerzeichnisAnsicht(t *testing.T) {
	e := einstellungen.Vorgaben().Editor
	e.AnsichtGutAb, e.AnsichtUmsteigeMuster, e.AnsichtToleranzen = 97, "Bf$", []int{3, 5}
	e.AnsichtVergleichVorgabe, e.AnsichtVergleichAbstaende = 14, []int{2, 14}
	v, _ := LadeVerzeichnis(e, vorgabeGattungen)
	d := NeuerDienst(v, &testLeser{zeilen: &testZeilen{daten: [][]any{{"2026-10-06", "2026-10-07"}}}}, e)
	mux := frische.NeuerMux(frische.Lebensdauern{})
	d.Routen(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	r, _ := http.Get(srv.URL + "/erkunden/verzeichnis")
	var vz struct {
		Ansicht        map[string]any `json:"ansicht"`
		MaxDimensionen int            `json:"max_dimensionen"`
	}
	json.NewDecoder(r.Body).Decode(&vz)
	r.Body.Close()
	a := vz.Ansicht
	if r.StatusCode != 200 || a["gut_ab"] != 97.0 || a["umsteige_muster"] != "Bf$" || fmt.Sprint(a["toleranzen"]) != "[3 5]" || a["suche_verzug_ms"] != 250.0 || vz.MaxDimensionen != e.MaxDimensionen ||
		a["vergleich_vorgabe"] != 14.0 || fmt.Sprint(a["vergleich_abstaende"]) != "[2 14]" || a["vergleich_schritt"] != 5.0 ||
		a["vergleich_art"] != "senkrecht" || a["warnungen_aktuell_ms"] != 3600000.0 || a["wetter_fenster_min"] != 30.0 ||
		a["unterschied_kennzahl"] != "verspaetung" || a["unterschied_absolut"] != 2.0 || a["unterschied_min_ankuenfte"] != 3.0 {
		t.Fatalf("Ansicht im Verzeichnis: %d %v", r.StatusCode, vz)
	}
}
