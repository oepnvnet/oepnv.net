package einstellungen

import "testing"

func TestFahrzeugStufen(t *testing.T) {
	s, err := Vorgaben().Auskunft.FahrzeugStufen()
	if err != nil || len(s) != 3 || s[0].KachelZoom != 5 || len(s[0].Klassen) != 1 || len(s[2].Klassen) != len(FahrzeugKlassen) {
		t.Fatalf("Vorgabe: %+v, %v", s, err)
	}
	for _, falsch := range [][]string{
		{"0|5|zug", "8|4|bus"}, // Kachelzoom fällt
		{"0|5|zug", "0|8|bus"}, // ab_zoom steigt nicht
		{"3|5|zug"},            // beginnt nicht bei 0
		{"0|5|zuege"},          // Klasse unbekannt
		{"0|5"},                // Teil fehlt
		{},                     // leer
	} {
		a := Vorgaben().Auskunft
		a.KarteFahrzeugeStufen = falsch
		if _, err := a.FahrzeugStufen(); err == nil {
			t.Errorf("%q müsste abgewiesen werden", falsch)
		}
	}
}
