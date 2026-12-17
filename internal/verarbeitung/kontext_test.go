package verarbeitung

import (
	"os"
	"testing"
	"time"

	"github.com/oepnvnet/server/internal/rohspeicher"
)

var testZeit = time.Date(2026, 10, 6, 10, 0, 0, 0, time.UTC)

func antwort(quelle, strom string, zeit time.Time, inhalt []byte) Kontext {
	zone, _ := time.LoadLocation("Europe/Berlin")
	return Kontext{Quelle: quelle, Zone: zone, Datensatz: rohspeicher.Datensatz{Zeit: zeit, Strom: strom, Art: rohspeicher.ArtAntwort, Inhalt: inhalt}}
}

func testdatei(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func verarbeite(t *testing.T, p Parser, k Kontext) *sammler {
	t.Helper()
	aus := &sammler{}
	if err := p.Verarbeite(k, aus); err != nil {
		t.Fatal(err)
	}
	return aus
}

func TestBestandErkenntAenderungUndWegfall(t *testing.T) {
	b := bestand{}
	r := b.runde("s")
	if !r.geaendert("a", 1) || !r.geaendert("b", 2) || r.geaendert("a", 1) {
		t.Fatal("erste Runde: alles neu, Doppeltes einmal")
	}
	if weg := r.ende(); len(weg) != 0 {
		t.Fatalf("erste Runde ohne Wegfall: %v", weg)
	}
	r = b.runde("s")
	if r.geaendert("a", 1) || !r.geaendert("c", 3) {
		t.Fatal("zweite Runde: a gleich, c neu")
	}
	if weg := r.ende(); len(weg) != 1 || weg[0] != "b" {
		t.Fatalf("b fehlt jetzt: %v", weg)
	}
	if b.runde("anders").geaendert("a", 1) != true {
		t.Fatal("Ströme sind getrennt")
	}
}

func TestFlexWerte(t *testing.T) {
	zone, _ := time.LoadLocation("Europe/Berlin")
	if z := flexZeit([]byte(`1791240000`), zone); z == nil || z.Unix() != 1791240000 {
		t.Fatalf("Unix-Sekunden: %v", z)
	}
	if z := flexZeit([]byte(`"2026-10-06T10:16:10.000+00:00"`), zone); z == nil || !z.Equal(time.Date(2026, 10, 6, 10, 16, 10, 0, time.UTC)) {
		t.Fatalf("RFC 3339: %v", z)
	}
	if z := textZeit("30.03.2026", zone); z == nil || !z.Equal(time.Date(2026, 3, 29, 22, 0, 0, 0, time.UTC)) {
		t.Fatalf("Datum in Ortszeit: %v", z)
	}
	if flexZeit([]byte(`null`), zone) != nil || textZeit("bald", zone) != nil {
		t.Fatal("unlesbare Zeit soll nil sein")
	}
	if *flexZahl([]byte(`"50.5"`)) != 50.5 || flexZahl([]byte(`"x"`)) != nil || *flexUint32([]byte(`3`)) != 3 || flexUint32([]byte(`-1`)) != nil {
		t.Fatal("Zahlen")
	}
	if flexBool([]byte(`"true"`)) != 1 || flexBool([]byte(`1`)) != 1 || flexBool([]byte(`false`)) != 0 {
		t.Fatal("Wahrheitswerte")
	}
	var f *float64
	if fingerabdruck(f) == fingerabdruck(zeiger(0.0)) || fingerabdruck(zeiger(1.5)) != fingerabdruck(zeiger(1.5)) {
		t.Fatal("Fingerabdruck über Zeigerwerte")
	}
}

func TestDokumentNurBeiAenderung(t *testing.T) {
	p := NeuDokument()
	a := verarbeite(t, p, antwort("stada", "u", testZeit, []byte(`{"a":1}`)))
	if z := a.z["dokument"]; len(z) != 1 || z[0][0] != "stada" || z[0][1] != "u" || z[0][3] != uint64(7) || z[0][4] != `{"a":1}` {
		t.Fatalf("erstes Dokument: %v", a.z)
	}
	if a := verarbeite(t, p, antwort("stada", "u", testZeit.Add(time.Hour), []byte(`{"a":1}`))); len(a.z) != 0 {
		t.Fatalf("unverändert soll nichts schreiben: %v", a.z)
	}
	if a := verarbeite(t, p, antwort("stada", "u", testZeit.Add(2*time.Hour), []byte(`{"a":2}`))); len(a.z["dokument"]) != 1 {
		t.Fatalf("Änderung fehlt: %v", a.z)
	}
	if a := verarbeite(t, p, antwort("stada", "v", testZeit, []byte(`{"a":2}`))); len(a.z["dokument"]) != 1 {
		t.Fatal("anderer Strom ist eigenes Dokument")
	}
}
