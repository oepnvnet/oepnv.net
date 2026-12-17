package gleise

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestEchtesGleisnetz liest einen OSM-Auszug (FS_TEST_OSM, etwa bremen-latest.osm.pbf von Geofabrik).
func TestEchtesGleisnetz(t *testing.T) {
	pfad := os.Getenv("FS_TEST_OSM")
	if pfad == "" {
		t.Skip("FS_TEST_OSM nicht gesetzt")
	}
	beginn := time.Now()
	n, err := LiesDatei(context.Background(), pfad, Filter{Arten: []string{"rail", "light_rail", "subway", "tram", "narrow_gauge"}, OhneService: []string{"yard", "siding", "spur"}}, 4, 250)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d Knoten, %d Kanten, Stand %s, gelesen in %v", len(n.Knoten), len(n.Kanten), n.Stand.Format(time.RFC3339), time.Since(beginn))
	// Bremen Hbf → Bremen-Vegesack (rund 18 km Luftlinie, Strecke über Burg)
	hbf, vegesack := Punkt{53.08321, 8.8136}, Punkt{53.16972, 8.62997}
	beginn = time.Now()
	weg, laenge, _, ok := n.Weg(n.Fange(hbf, 250, 6), n.Fange(vegesack, 250, 6), 1.5*Meter(hbf, vegesack), 2)
	if !ok {
		t.Fatal("kein Weg Bremen Hbf → Vegesack")
	}
	t.Logf("Weg %.1f km (Luftlinie %.1f km), %d Punkte, vereinfacht 10 m: %d, 100 m: %d, 500 m: %d, in %v", laenge/1000, Meter(hbf, vegesack)/1000, len(weg),
		len(Vereinfache(weg, 10)), len(Vereinfache(weg, 100)), len(Vereinfache(weg, 500)), time.Since(beginn))
	if laenge < Meter(hbf, vegesack) || laenge > 1.4*Meter(hbf, vegesack) {
		t.Fatalf("Länge %.0f m unplausibel", laenge)
	}
}

// TestZweiAuszuege liest denselben Auszug zweimal: Wege an Grenzen stehen in beiden und zählen einmal.
func TestZweiAuszuege(t *testing.T) {
	pfad := os.Getenv("FS_TEST_OSM")
	if pfad == "" {
		t.Skip("FS_TEST_OSM nicht gesetzt")
	}
	f := Filter{Arten: []string{"rail", "light_rail", "subway", "tram", "narrow_gauge"}, OhneService: []string{"yard", "siding", "spur"}}
	eins, err := LiesDateien(context.Background(), []string{pfad}, f, 2, 250)
	if err != nil {
		t.Fatal(err)
	}
	zwei, err := LiesDateien(context.Background(), []string{pfad, pfad}, f, 2, 250)
	if err != nil {
		t.Fatal(err)
	}
	if len(eins.Kanten) != len(zwei.Kanten) || len(eins.Knoten) != len(zwei.Knoten) {
		t.Fatalf("doppelt gelesen: %d/%d Kanten, %d/%d Knoten", len(eins.Kanten), len(zwei.Kanten), len(eins.Knoten), len(zwei.Knoten))
	}
}

// TestNetzSpeichern liest das Netz, speichert es und lädt es wieder: gleiche Kanten, gleiche Wege.
func TestNetzSpeichern(t *testing.T) {
	pfad := os.Getenv("FS_TEST_OSM")
	if pfad == "" {
		t.Skip("FS_TEST_OSM nicht gesetzt")
	}
	f := Filter{Arten: []string{"rail", "light_rail", "subway", "tram", "narrow_gauge"}, OhneService: []string{"yard", "siding", "spur"}}
	n, err := LiesDateien(context.Background(), []string{pfad}, f, 2, 250)
	if err != nil {
		t.Fatal(err)
	}
	datei := t.TempDir() + "/netz.gob.zst"
	q := []NetzQuelle{{URL: "https://example.org/bremen.osm.pbf", Geladen: time.Now()}}
	if err := SchreibeNetz(datei, n, f, q); err != nil {
		t.Fatal(err)
	}
	m, q2, err := LiesNetz(datei, f, 250)
	if err != nil || len(q2) != 1 || len(m.Kanten) != len(n.Kanten) || len(m.Knoten) != len(n.Knoten) {
		t.Fatalf("zurück: %v, %d/%d Kanten", err, len(m.Kanten), len(n.Kanten))
	}
	hbf, vegesack := Punkt{53.08321, 8.8136}, Punkt{53.16972, 8.62997}
	_, l1, _, _ := n.Weg(n.Fange(hbf, 250, 6), n.Fange(vegesack, 250, 6), 30000, 2)
	_, l2, _, _ := m.Weg(m.Fange(hbf, 250, 6), m.Fange(vegesack, 250, 6), 30000, 2)
	if l1 == 0 || l2 < l1-5 || l2 > l1+5 {
		t.Fatalf("Weg vorher %.0f m, nachher %.0f m", l1, l2)
	}
	f.Arten = []string{"rail"}
	if _, _, err := LiesNetz(datei, f, 250); err == nil {
		t.Fatal("anderer Filter: Fehler erwartet")
	}
	info, _ := os.Stat(datei)
	t.Logf("Netz gespeichert: %d Byte", info.Size())
}
