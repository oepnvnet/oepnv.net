package gleise

import (
	"math"
	"slices"
	"testing"
)

func TestRichtungVon(t *testing.T) {
	for _, f := range []struct {
		schluessel, merkmale string
		r                    uint8
	}{
		{"highway", "highway=residential", beideRichtungen},
		{"highway", "highway=residential oneway=yes", nurVorwaerts},
		{"highway", "highway=primary oneway=-1", nurRueckwaerts},
		{"highway", "highway=primary oneway=yes oneway:bus=no", beideRichtungen},
		{"highway", "highway=primary oneway=yes oneway:psv=no", beideRichtungen},
		{"highway", "highway=secondary junction=roundabout", nurVorwaerts},
		{"highway", "highway=secondary junction=roundabout oneway=no", beideRichtungen},
		{"highway", "highway=motorway", nurVorwaerts},
		{"highway", "highway=motorway_link oneway=no", beideRichtungen},
		{"highway", "highway=tertiary oneway=reversible", beideRichtungen},
		{"railway", "railway=rail oneway=yes", beideRichtungen},
	} {
		if r := RichtungVon(f.schluessel, merkmale(f.merkmale)); r != f.r {
			t.Errorf("%s: %d, erwartet %d", f.merkmale, r, f.r)
		}
	}
}

// fahrbahnen: eine Straße mit getrennten Fahrbahnen, Süden nach Osten (Knoten 0→1), Norden 22 m daneben nach Westen
// (2→3), an beiden Enden verbunden.
func fahrbahnen() *Netz {
	s0, s1 := Punkt{52.0, 13.0}, Punkt{52.0, 13.01}
	n0, n1 := Punkt{52.0002, 13.0}, Punkt{52.0002, 13.01}
	n := &Netz{Knoten: []Punkt{s0, s1, n1, n0}, Arten: []string{"primary"}}
	n.nach = make([][]int32, 4)
	kante := func(a, b int32, p []Punkt, r uint8) {
		n.fuegeKante(a, b, p, 0, 50)
		n.Kanten[len(n.Kanten)-1].Richtung = r
	}
	kante(0, 1, []Punkt{s0, s1}, nurVorwaerts)
	kante(2, 3, []Punkt{n1, n0}, nurVorwaerts)
	kante(1, 2, []Punkt{s1, n1}, beideRichtungen)
	kante(3, 0, []Punkt{n0, s0}, beideRichtungen)
	n.baueRaster(60)
	return n
}

func mittlereBreite(p []Punkt) float64 {
	s := 0.0
	for _, q := range p {
		s += q[0]
	}
	return s / float64(len(p))
}

// Die Gegenrichtung fährt auf ihrer eigenen Fahrbahn, auch wenn die Halte näher an der anderen liegen.
func TestGegenrichtungAufEigenerFahrbahn(t *testing.T) {
	n := fahrbahnen()
	p, q := Punkt{51.99995, 13.002}, Punkt{51.99995, 13.008}
	r := Regeln{Fang: 60, Kandidaten: 4, Umweg: 3, FangGewicht: 2, Toleranzen: []float64{1}, Kerne: 1, Suche: 100}
	s, b, _ := n.Lege([]Abschnitt{{Von: "p", Nach: "q", VonP: p, NachP: q}, {Von: "q", Nach: "p", VonP: q, NachP: p}}, r, nil)
	if len(s) != 2 || b.Gegenrichtung != 1 || b.Gleich != 0 {
		t.Fatalf("Hin- und Rückweg getrennt erwartet: %d Strecken, Bericht %+v", len(s), b)
	}
	for _, x := range s {
		w, _ := Dekodiere(x.Stufen[0])
		if br := mittlereBreite(w); (x.Von == "p") != (br < 52.0001) {
			t.Fatalf("%s→%s auf der falschen Fahrbahn (mittlere Breite %.5f)", x.Von, x.Nach, br)
		}
	}
	// Ohne Richtung nähme die Rückfahrt die nähere, südliche Fahrbahn gegen die Einbahnstraße
	start, ziel := n.Fange(q, 60, 4), n.Fange(p, 60, 4)
	w, _, _, _ := n.weg(start, ziel, 2000, 2, false)
	if mittlereBreite(w) > 52.0001 {
		t.Fatal("ohne Richtung sollte die südliche Fahrbahn näher liegen; der Test prüft sonst nichts")
	}
}

// Findet sich kein Weg in Fahrtrichtung (Einbahnstraße ohne Ausweg, Fehler im Netz), fährt das Fahrzeug lieber
// dagegen als auf der Luftlinie.
func TestOhneWegInFahrtrichtung(t *testing.T) {
	n := &Netz{Knoten: []Punkt{{52, 13}, {52, 13.01}}, Arten: []string{"residential"}}
	n.nach = make([][]int32, 2)
	n.fuegeKante(0, 1, []Punkt{{52, 13}, {52, 13.01}}, 0, 50)
	n.Kanten[0].Richtung = nurVorwaerts
	n.baueRaster(60)
	s, b, _ := n.Lege([]Abschnitt{{Von: "q", Nach: "p", VonP: Punkt{52, 13.008}, NachP: Punkt{52, 13.002}}},
		Regeln{Fang: 60, Kandidaten: 4, Umweg: 3, FangGewicht: 2, Toleranzen: []float64{1}, Kerne: 1, Suche: 100}, nil)
	if len(s) != 1 || b.OhneRichtung != 1 {
		t.Fatalf("ein Weg gegen die Einbahnstraße erwartet: %+v", b)
	}
}

// Folgt der Rückweg dem umgedrehten Hinweg, wird er nicht gespeichert.
func TestRueckwegWieHinweg(t *testing.T) {
	n := tempoNetz()
	p, q := Punkt{52.00003, 13.01}, Punkt{51.99997, 13.09}
	s, b, _ := n.Lege([]Abschnitt{{Von: "a", Nach: "b", VonP: p, NachP: q}, {Von: "b", Nach: "a", VonP: q, NachP: p}},
		Regeln{Fang: 60, Kandidaten: 4, Umweg: 3, FangGewicht: 2, Toleranzen: []float64{1}, Kerne: 1, Suche: 100}, nil)
	if len(s) != 1 || s[0].Von != "a" || b.Gleich != 1 || b.Gegenrichtung != 0 {
		t.Fatalf("nur der Hinweg erwartet: %d Strecken, %+v", len(s), b)
	}
}

func TestWeichtAb(t *testing.T) {
	a := []Punkt{versetzt(mitte, 0, 0), versetzt(mitte, 100, 0), versetzt(mitte, 200, 0)}
	b := []Punkt{versetzt(mitte, 0, 1.5), versetzt(mitte, 50, -1), versetzt(mitte, 150, 2), versetzt(mitte, 200, 0)}
	if WeichtAb(a, b, richtungAbweichung) {
		t.Fatal("bis 2 m daneben gilt als gleich")
	}
	c := []Punkt{versetzt(mitte, 0, 0), versetzt(mitte, 100, 0), versetzt(mitte, 230, 0)}
	if !WeichtAb(a, c, richtungAbweichung) {
		t.Fatal("30 m länger am Ende gilt als abweichend")
	}
	if d := abstandZuStrecke(versetzt(mitte, 50, 10), a[0], a[1]); math.Abs(d-10) > 0.1 {
		t.Fatalf("Abstand %.2f statt 10 m", d)
	}
}

// umweg: Straße West–Ost 4–0–1–2, zwischen 0 und 1 Einbahnstraße nach Osten; ein Umweg 2–3–0 im Norden.
func umweg(r uint8) *Netz {
	k := map[int32]Punkt{4: {52, 12.99}, 0: {52, 13.0}, 1: {52, 13.01}, 2: {52, 13.02}, 3: {52.003, 13.01}}
	n := &Netz{Knoten: []Punkt{k[0], k[1], k[2], k[3], k[4]}, Arten: []string{"residential"}}
	n.nach = make([][]int32, 5)
	kante := func(a, b int32, r uint8) {
		n.fuegeKante(a, b, []Punkt{k[a], k[b]}, 0, 50)
		n.Kanten[len(n.Kanten)-1].Richtung = r
	}
	kante(4, 0, beideRichtungen)
	kante(0, 1, r)
	kante(1, 2, beideRichtungen)
	kante(0, 3, beideRichtungen)
	kante(3, 2, beideRichtungen)
	n.baueRaster(60)
	return n
}

// Gegen eine Einbahnstraße nimmt der Weg den Umweg: durch sie hindurch, aus ihr heraus und in sie hinein.
func TestEinbahnstrasseMitUmweg(t *testing.T) {
	n := umweg(nurVorwaerts)
	nord := func(von, nach Punkt) bool {
		w, _, _, ok := n.Weg(n.Fange(von, 10, 2), n.Fange(nach, 10, 2), 10000, 2)
		return ok && slices.ContainsFunc(w, func(p Punkt) bool { return p[0] > 52.002 })
	}
	if !nord(Punkt{52, 13.015}, Punkt{52, 12.995}) {
		t.Error("von Osten nach Westen durch die Einbahnstraße: Umweg im Norden erwartet")
	}
	if !nord(Punkt{52, 13.005}, Punkt{52, 12.995}) {
		t.Error("Start in der Einbahnstraße, Ziel im Westen: erst nach Osten hinaus, dann Umweg")
	}
	if !nord(Punkt{52, 13.015}, Punkt{52, 13.005}) {
		t.Error("Ziel in der Einbahnstraße, von Osten: nur von Westen her hinein, also Umweg")
	}
	if nord(Punkt{52, 12.995}, Punkt{52, 13.015}) {
		t.Error("in Fahrtrichtung geradeaus, ohne Umweg")
	}
	// oneway=-1: nur nach Westen; ein Ziel darin erreicht man von Westen nur über den Umweg
	n = umweg(nurRueckwaerts)
	if !nord(Punkt{52, 12.995}, Punkt{52, 13.005}) {
		t.Error("Ziel in einer Einbahnstraße nach Westen, von Westen: Umweg erwartet")
	}
}
