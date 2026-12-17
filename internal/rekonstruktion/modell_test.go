package rekonstruktion

import "testing"

func TestZugNummer(t *testing.T) {
	for ein, aus := range map[string]string{"005431": "5431", " 597 ": "597", "000": "000", "": "", "SJ1": "SJ1", "0A12": "0A12", "82000": "82000"} {
		if n := ZugNummer(ein); n != aus {
			t.Fatalf("%q: %q, erwartet %q", ein, n, aus)
		}
	}
}

// Aktiv und die Bitlisten halten höchstens aktivTageMax Tage; früher wuchsen sie mit jedem je gefragten Tag.
func TestAktivBehaeltNurDieLetztenTage(t *testing.T) {
	p := testPlan(t)
	p.Kalender[0].Von, p.Kalender[0].Bis = testTag-200, testTag+200
	for d := testTag - 100; d < testTag; d++ {
		if len(p.Aktiv(d)) == 0 || p.aktivBits(d) == nil {
			t.Fatalf("%s ohne Fahrten", d)
		}
	}
	if len(p.aktiv) != aktivTageMax || len(p.bits) != aktivTageMax {
		t.Fatalf("%d Tage in Aktiv, %d Bitlisten, höchstens %d", len(p.aktiv), len(p.bits), aktivTageMax)
	}
	if _, ok := p.aktiv[testTag-1]; !ok {
		t.Fatal("der zuletzt gefragte Tag fehlt")
	}
	if len(p.Aktiv(testTag-100)) != 7 {
		t.Fatal("ein entfernter Tag entsteht neu")
	}
}
