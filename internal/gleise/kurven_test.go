package gleise

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/oepnvnet/server/internal/einstellungen"
)

// versetzt liefert den Punkt dx Meter östlich und dy Meter nördlich von p.
func versetzt(p Punkt, dx, dy float64) Punkt {
	return Punkt{p[0] + dy/110_574, p[1] + dx/(111_320*math.Cos(p[0]*math.Pi/180))}
}

var mitte = Punkt{53.6, 10.0}

// ecke: 120 m nach Osten, dann 120 m nach Norden, die Ecke als ein Punkt wie an einer Kreuzung in OpenStreetMap.
func ecke() []Punkt {
	var p []Punkt
	for x := 0.0; x <= 120; x += 10 {
		p = append(p, versetzt(mitte, x, 0))
	}
	for y := 10.0; y <= 120; y += 10 {
		p = append(p, versetzt(mitte, 120, y))
	}
	return p
}

// bogen: 100 m gerade, ein Viertelkreis mit Halbmesser r (Punkte alle 3 m), 100 m gerade.
func bogen(r float64) []Punkt {
	var p []Punkt
	for x := 0.0; x <= 100; x += 10 {
		p = append(p, versetzt(mitte, x, 0))
	}
	schritte := int(r * math.Pi / 2 / 3)
	for i := 1; i <= schritte; i++ {
		w := float64(i) / float64(schritte) * math.Pi / 2
		p = append(p, versetzt(mitte, 100+r*math.Sin(w), r-r*math.Cos(w)))
	}
	for y := 10.0; y <= 100; y += 10 {
		p = append(p, versetzt(mitte, 100+r, r+y))
	}
	return p
}

func TestKurveAnDerEcke(t *testing.T) {
	k := KurvenStrasse.Kurven(ecke())
	if len(k) != 1 {
		t.Fatalf("eine Kurve an der Ecke erwartet: %+v", k)
	}
	if k[0].Kmh < 14 || k[0].Kmh > 17 {
		t.Fatalf("Bus biegt mit 14 bis 17 km/h ab, nicht %.1f", k[0].Kmh)
	}
	if k[0].Von < 95 || k[0].Bis > 145 || k[0].Bis-k[0].Von < 6 {
		t.Fatalf("Kurve um die Ecke bei 120 m: %.0f bis %.0f m", k[0].Von, k[0].Bis)
	}
}

func TestKurveImKreisverkehr(t *testing.T) {
	for _, f := range []struct{ r, kmh float64 }{{15, 15.3}, {20, 17.6}} {
		k := KurvenStrasse.Kurven(bogen(f.r))
		if len(k) != 1 || math.Abs(k[0].Kmh-f.kmh) > 1 {
			t.Fatalf("Halbmesser %.0f m: eine Kurve mit %.1f km/h erwartet: %+v", f.r, f.kmh, k)
		}
		if bogenLaenge := f.r * math.Pi / 2; k[0].Bis-k[0].Von < bogenLaenge*0.8 {
			t.Fatalf("Halbmesser %.0f m: die Kurve deckt den Bogen (%.0f m), nicht nur %.0f m", f.r, bogenLaenge, k[0].Bis-k[0].Von)
		}
	}
	// Ein weiter Bogen begrenzt eine Straße mit Tempo 50 nicht; noch weitere zählen gar nicht
	weit := bogen(300)
	l := Ueberlagere([]Lauf{{1000, 50}}, KurvenStrasse.Kurven(weit))
	if len(l) != 1 || l[0].Kmh != 50 {
		t.Fatalf("Bogen mit 300 m auf Tempo 50: unverändert erwartet, %v", l)
	}
	if k := KurvenGleis.Kurven(bogen(400)); len(k) != 0 {
		t.Fatalf("Gleisbogen mit 400 m: keine Kurve erwartet, %+v", k)
	}
}

// Unruhige Punkte auf gerader Strecke machen keine Kurve.
func TestKeineKurveAusUnruhe(t *testing.T) {
	z := rand.New(rand.NewPCG(1, 2))
	var p []Punkt
	for x := 0.0; x <= 600; x += 4 {
		p = append(p, versetzt(mitte, x, (z.Float64()-0.5)*1.0))
	}
	if k := KurvenStrasse.Kurven(p); len(k) != 0 {
		t.Fatalf("gerade Strecke mit ±0,5 m Unruhe: keine Kurve erwartet, %+v", k)
	}
}

func TestUeberlagere(t *testing.T) {
	l := Ueberlagere([]Lauf{{100, 50}, {100, 30}}, []Kurve{{Von: 40, Bis: 60, Kmh: 15.7}, {Von: 150, Bis: 170, Kmh: 40}})
	if !slices.Equal(l, []Lauf{{40, 50}, {20, 15}, {40, 50}, {100, 30}}) {
		t.Fatalf("Kurve in Tempo 50 schneidet einen Lauf mit 15 km/h heraus; eine Kurve über Tempo 30 ändert nichts: %v", l)
	}
	// Ein Rest unter 6 m zwischen zwei Kurven geht in der langsameren auf
	l = Ueberlagere([]Lauf{{200, 50}}, []Kurve{{Von: 50, Bis: 70, Kmh: 20}, {Von: 73, Bis: 90, Kmh: 25}})
	if !slices.Equal(l, []Lauf{{50, 50}, {23, 20}, {17, 25}, {110, 50}}) {
		t.Fatalf("kurzer Rest zwischen Kurven: %v", l)
	}
}

// Mit der Vorgabe der feinsten Stufe bleibt der Verlauf auf einer kurvigen Strecke höchstens 1,6 m neben dem Weg von
// OpenStreetMap, gemessen an der kodierten Polyline, die die Seite bekommt.
func TestLageFeinsteStufe(t *testing.T) {
	v := einstellungen.Vorgaben()
	for name, tol := range map[string]int{"strassen": v.Strassen.Toleranzen[0], "gleise": v.Gleise.Toleranzen[0]} {
		voll := bogen(25)
		p, err := Dekodiere(Kodiere(Vereinfache(voll, float64(tol))))
		if err != nil {
			t.Fatal(err)
		}
		n := &Netz{Knoten: []Punkt{voll[0], voll[len(voll)-1]}, Arten: []string{"x"}}
		n.nach = make([][]int32, 2)
		n.fuegeKante(0, 1, voll, 0, 50)
		n.baueRaster(50)
		weit := 0.0
		for _, q := range entlang(p, 1) {
			if f := n.Fange(q, 30, 1); len(f) > 0 {
				weit = math.Max(weit, f[0].Abstand)
			} else {
				weit = 30
			}
		}
		if weit > 1.6 {
			t.Errorf("%s: feinste Stufe %d m weicht bis %.1f m vom Weg ab, höchstens 1,6 m erlaubt", name, tol, weit)
		}
	}
}

// entlang liefert Punkte alle schritt Meter entlang p (linear in Breite/Länge, wie die Seite in Mercator).
func entlang(p []Punkt, schritt float64) []Punkt {
	var aus []Punkt
	for i := 1; i < len(p); i++ {
		m := Meter(p[i-1], p[i])
		n := max(1, int(math.Ceil(m/schritt)))
		for k := range n {
			t := float64(k) / float64(n)
			aus = append(aus, Punkt{p[i-1][0] + t*(p[i][0]-p[i-1][0]), p[i-1][1] + t*(p[i][1]-p[i-1][1])})
		}
	}
	if len(p) > 0 {
		aus = append(aus, p[len(p)-1])
	}
	return aus
}

// Lege schreibt die Kurve als eigenen Lauf ins Tempo der Strecke.
func TestLegeMitKurve(t *testing.T) {
	p := ecke()
	n := &Netz{Knoten: []Punkt{p[0], p[len(p)-1]}, Arten: []string{"residential"}}
	n.nach = make([][]int32, 2)
	n.fuegeKante(0, 1, p, 0, 50)
	n.baueRaster(50)
	s, _, _ := n.Lege([]Abschnitt{{Von: "a", Nach: "b", VonP: p[0], NachP: p[len(p)-1]}},
		Regeln{Fang: 30, Kandidaten: 2, Umweg: 3, FangGewicht: 2, Toleranzen: []float64{1}, Kerne: 1, Suche: 100, Kurven: KurvenStrasse}, nil)
	if len(s) != 1 || len(s[0].Tempo) != 6 || s[0].Tempo[1] != 50 || s[0].Tempo[3] > 17 || s[0].Tempo[5] != 50 {
		t.Fatalf("Tempo 50, an der Ecke langsam, dann 50 erwartet: %+v", s)
	}
}
