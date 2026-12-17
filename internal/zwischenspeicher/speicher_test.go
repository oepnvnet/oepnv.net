package zwischenspeicher

import (
	"testing"

	dto "github.com/prometheus/client_model/go"
)

func TestSpeicherBleibtInDerGrenze(t *testing.T) {
	z := Neu("test_speicher")
	s := NeuerSpeicher[int, string](z, 1000)
	for i := range 100 {
		s.Lege(i, "x", 100)
		if _, ok := s.Hole(i); !ok {
			t.Fatalf("eben abgelegt, nicht gefunden: %d", i)
		}
	}
	if s.Bytes() > 1000 || s.Laenge() != 10 {
		t.Fatalf("%d Bytes in %d Einträgen, Grenze 1000", s.Bytes(), s.Laenge())
	}
	// der zuletzt genutzte bleibt, der älteste fällt heraus
	s.Hole(90)
	s.Lege(100, "y", 100)
	if _, ok := s.Hole(90); !ok {
		t.Fatal("zuletzt genutzter Eintrag fehlt")
	}
	if _, ok := s.Hole(91); ok {
		t.Fatal("ältester Eintrag ist noch da")
	}
	var m dto.Metric
	z.bytes.Write(&m)
	if g := m.GetGauge().GetValue(); g != float64(s.Bytes()) {
		t.Fatalf("Metrik %v, Speicher %d", g, s.Bytes())
	}
	s.Lege(200, "gross", 300) // über einem Viertel der Grenze: kommt nicht hinein
	if _, ok := s.Hole(200); ok {
		t.Fatal("zu großer Eintrag wurde abgelegt")
	}
	s.Leere()
	if s.Bytes() != 0 || s.Laenge() != 0 {
		t.Fatal("Leere ließ Einträge stehen")
	}
}
