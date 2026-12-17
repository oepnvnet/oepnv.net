package gleise

import (
	"math"
	"testing"
)

// testNetz: Hauptstrecke West–Ost auf Breite 52,0 (Knoten 0–1–2), bei Länge 13,05 zweigt eine Strecke nach
// Norden ab (Knoten 1–3); parallel 30 m nördlich ein zweites Gleis 4–5 ohne Verbindung.
func testNetz() *Netz {
	n := &Netz{Knoten: []Punkt{{52, 13}, {52, 13.05}, {52, 13.1}, {52.05, 13.05}, {52.00027, 13}, {52.00027, 13.1}}, Arten: []string{"rail", "tram"}}
	n.nach = make([][]int32, len(n.Knoten))
	n.fuegeKante(0, 1, []Punkt{{52, 13}, {52, 13.025}, {52, 13.05}}, 0, 100)
	n.fuegeKante(1, 2, []Punkt{{52, 13.05}, {52, 13.1}}, 0, 100)
	n.fuegeKante(1, 3, []Punkt{{52, 13.05}, {52.025, 13.05}, {52.05, 13.05}}, 0, 100)
	n.fuegeKante(4, 5, []Punkt{{52.00027, 13}, {52.00027, 13.1}}, 1, 50) // Straßenbahn
	n.baueRaster(250)
	return n
}

func TestFange(t *testing.T) {
	n := testNetz()
	f := n.Fange(Punkt{52.0001, 13.02}, 100, 4)
	if len(f) != 2 || f[0].Kante != 0 || f[1].Kante != 3 {
		t.Fatalf("Hauptgleis zuerst, Parallelgleis danach: %+v", f)
	}
	if math.Abs(f[0].Abstand-11) > 2 || math.Abs(f[0].Pos-Meter(Punkt{52, 13}, Punkt{52, 13.02})) > 5 {
		t.Fatalf("Abstand und Lage: %+v", f[0])
	}
	if f := n.Fange(Punkt{52.0001, 13.02}, 100, 1); len(f) != 1 {
		t.Fatalf("höchstens 1: %+v", f)
	}
	if f := n.Fange(Punkt{53, 13}, 500, 4); len(f) != 0 {
		t.Fatalf("weit weg: %+v", f)
	}
}

func TestWeg(t *testing.T) {
	n := testNetz()
	start := n.Fange(Punkt{52.0001, 13.01}, 100, 4)
	ziel := n.Fange(Punkt{52.04, 13.0501}, 100, 4)
	weg, laenge, _, ok := n.Weg(start, ziel, 20000, 2)
	if !ok {
		t.Fatal("Weg über die Abzweigung erwartet")
	}
	soll := Meter(Punkt{52, 13.01}, Punkt{52, 13.05}) + Meter(Punkt{52, 13.05}, Punkt{52.04, 13.05})
	if math.Abs(laenge-soll) > 20 {
		t.Fatalf("Länge %.0f, erwartet etwa %.0f", laenge, soll)
	}
	// über den Knoten der Abzweigung, Ende auf dem Nordast
	ueber := false
	for _, p := range weg {
		if p == (Punkt{52, 13.05}) {
			ueber = true
		}
	}
	if !ueber || weg[len(weg)-1][0] < 52.039 || weg[0][1] > 13.011 {
		t.Fatalf("Verlauf: %v", weg)
	}
	// Grenze zu klein
	if _, _, _, ok := n.Weg(start, ziel, 1000, 2); ok {
		t.Fatal("Grenze 1 km: kein Weg erwartet")
	}
	// auf derselben Kante
	z2 := n.Fange(Punkt{52, 13.04}, 50, 1)
	if w, l, _, ok := n.Weg(n.Fange(Punkt{52, 13.01}, 50, 1), z2, 20000, 2); !ok || math.Abs(l-Meter(Punkt{52, 13.01}, Punkt{52, 13.04})) > 5 || len(w) != 3 {
		t.Fatalf("dieselbe Kante: %v %.0f %v", w, l, ok)
	}
	// Parallelgleis ohne Verbindung zum Nordast: Start nur dort → kein Weg
	nurParallel := []Fang{n.naechste(3, Punkt{52.00027, 13.01})}
	if _, _, _, ok := n.Weg(nurParallel, ziel, 20000, 2); ok {
		t.Fatal("ohne Verbindung kein Weg")
	}
	// Rückrichtung: Verlauf beginnt im Norden
	if w, _, _, ok := n.Weg(ziel, start, 20000, 2); !ok || w[0][0] < 52.039 {
		t.Fatalf("Rückrichtung: %v", w)
	}
}

func TestVereinfache(t *testing.T) {
	var p []Punkt
	for i := range 101 {
		p = append(p, Punkt{52 + 0.00001*math.Sin(float64(i)), 13 + 0.001*float64(i)})
	}
	if v := Vereinfache(p, 10); len(v) != 2 {
		t.Fatalf("fast gerade (Abweichung 1 m) bei 10 m Toleranz: %d Punkte", len(v))
	}
	p[50][0] += 0.001 // Spitze um 111 m: sie und ihre Nachbarn bleiben
	if v := Vereinfache(p, 10); len(v) != 5 || v[2] != p[50] {
		t.Fatalf("Knick bleibt: %v", v)
	}
	if v := Vereinfache(p, 500); len(v) != 2 {
		t.Fatalf("500 m Toleranz: %d", len(v))
	}
}

func TestPolyline(t *testing.T) {
	// Beispiel aus der Beschreibung des Formats (Google)
	p := []Punkt{{38.5, -120.2}, {40.7, -120.95}, {43.252, -126.453}}
	if s := Kodiere(p); s != "_p~iF~ps|U_ulLnnqC_mqNvxq`@" {
		t.Fatalf("Kodierung: %q", s)
	}
	q, err := Dekodiere(Kodiere(p))
	if err != nil || len(q) != 3 || q[2] != p[2] {
		t.Fatalf("zurück: %v %v", q, err)
	}
	if _, err := Dekodiere("_p~iF~ps|U_"); err == nil {
		t.Fatal("abgeschnitten: Fehler erwartet")
	}
}

func TestLege(t *testing.T) {
	n := testNetz()
	ab := []Abschnitt{
		{Von: "W", Nach: "N", VonP: Punkt{52.0001, 13.01}, NachP: Punkt{52.04, 13.0501}},
		{Von: "W", Nach: "X", VonP: Punkt{52.0001, 13.01}, NachP: Punkt{53, 13}}, // fern von jedem Gleis
		{Von: "A", Nach: "B", VonP: Punkt{52.0001, 13.02}, NachP: Punkt{52.0001, 13.03}},
	}
	r := Regeln{Fang: 100, Kandidaten: 4, Umweg: 1.5, FangGewicht: 2, Toleranzen: []float64{10, 500}, Kerne: 2}
	alt := map[string]Strecke{"A|B": {Von: "A", Nach: "B", Meter: 1}}
	r.Suche = 200000
	s, b, fehl := n.Lege(ab, r, alt)
	if b.Gelegt != 2 || b.OhneGleis != 1 || len(s) != 2 || s[0].Von != "W" || len(s[0].Stufen) != 2 || s[1].Meter != 1 {
		t.Fatalf("%+v %+v", b, s)
	}
	// W → X: X liegt rund 111 km nördlich des Nordasts (52,05)
	if len(fehl) != 1 || fehl[0].Grund != "ohne_gleis" || fehl[0].GleisVon > 20 || fehl[0].GleisNach < 100000 {
		t.Fatalf("Fehlschlag: %+v", fehl)
	}
	p, _ := Dekodiere(s[0].Stufen[0])
	if len(p) < 3 { // über die Abzweigung
		t.Fatalf("Stufe 10 m: %v", p)
	}
}

func TestAbstandZuArt(t *testing.T) {
	n := testNetz()
	// 11 m neben dem Hauptgleis (rail), 19 m neben der Straßenbahn
	if d := n.AbstandZuArt(Punkt{52.0001, 13.02}, 500, []string{"tram"}); d < 15 || d > 25 {
		t.Fatalf("Straßenbahn: %.0f m", d)
	}
	if d := n.AbstandZuArt(Punkt{52.0001, 13.02}, 500, []string{"rail"}); d < 5 || d > 15 {
		t.Fatalf("Bahn: %.0f m", d)
	}
	if d := n.AbstandZuArt(Punkt{52.04, 13.06}, 500, []string{"tram"}); d != -1 {
		t.Fatalf("am Nordast keine Straßenbahn: %.0f", d)
	}
}

func TestPruefeLinie(t *testing.T) {
	n := testNetz()
	// zwei Halte an der Straßenbahn, einer weit weg
	halte := []Punkt{{52.0003, 13.02}, {52.0003, 13.08}, {52.3, 13.5}}
	if m := n.PruefeLinie(halte, 300, []string{"tram"}); m != 2 {
		t.Fatalf("2 Halte am Straßenbahngleis erwartet, %d", m)
	}
	if m := n.PruefeLinie(halte, 300, []string{"subway"}); m != 0 {
		t.Fatalf("keine U-Bahn: %d", m)
	}
}
