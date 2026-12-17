package verarbeitung

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/oepnvnet/server/internal/datenbank"
	"github.com/oepnvnet/server/internal/rohspeicher"
)

// Der Nachtrag liegt in <quelle>.nachtrag, die eigenen Quellen des zweiten Stapels in einer weiteren Wurzel: der
// Verarbeiter findet beide, liest sie mit dem Parser der Quelle und schreibt die Zeilen unter ihrem Namen.
func TestVerarbeiterLiestNachtragUndWeitereWurzel(t *testing.T) {
	e := testEinstellungen(t)
	weitere := filepath.Join(t.TempDir(), "eigen")
	e.Verarbeiter.WeitereRohspeicher = []string{weitere}
	e.Umwelt.Ab = "2026-11-01"
	strom := "https://www.pegelonline.wsv.de/webservices/rest-api/v2/stations/b475386c-30cc-453a-b3b7-1d17ace13595/W/measurements.json"
	t0 := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)

	nachtrag := schreiberFuer(t, e, "pegelonline.nachtrag", "keiner")
	if _, err := nachtrag.Schreibe(rohspeicher.Datensatz{Zeit: t0, Strom: strom, Art: rohspeicher.ArtAntwort, Inhalt: lese(t, "pegelonline_messwerte.json")}); err != nil {
		t.Fatal(err)
	}
	nachtrag.Schliesse()
	e2 := e
	e2.Rohspeicher.Pfad = weitere
	eigen := schreiberFuer(t, e2, "pegelonline", "keiner")
	if _, err := eigen.Schreibe(rohspeicher.Datensatz{Zeit: t0, Strom: "https://www.pegelonline.wsv.de/webservices/rest-api/v2/stations.json?includeTimeseries=true",
		Art: rohspeicher.ArtAntwort, Inhalt: lese(t, "pegelonline_stationen.json")}); err != nil {
		t.Fatal(err)
	}
	eigen.Schliesse()

	ziel := datenbank.NeuerSpeicher()
	v := verarbeiter(t, e, ziel)
	if q := v.Quellen(); !slices.Equal(q, []string{"pegelonline", "pegelonline.nachtrag"}) {
		t.Fatalf("Quellen %v, erwartet pegelonline und pegelonline.nachtrag", q)
	}
	for _, q := range v.Quellen() {
		if err := v.Durchlauf(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if ziel.Anzahl("umwelt_ort") != 3 || ziel.Anzahl("umwelt_punkt") != 6 {
		t.Fatalf("%d Orte und %d Werte, erwartet 3 und 6", ziel.Anzahl("umwelt_ort"), ziel.Anzahl("umwelt_punkt"))
	}
	for _, z := range append(ziel.Zeilen["umwelt_ort"], ziel.Zeilen["umwelt_punkt"]...) {
		if z[0] != "pegelonline" {
			t.Fatalf("Zeile unter %v statt pegelonline", z[0])
		}
	}
	if _, nr, ok, _ := ziel.Stand(ctx, "pegelonline.nachtrag"); !ok || nr != 1 {
		t.Fatalf("eigener Stand des Nachtrags fehlt: %d %v", nr, ok)
	}
}
