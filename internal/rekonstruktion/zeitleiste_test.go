package rekonstruktion

import (
	"testing"
	"time"
)

func TestKalenderUndBasis(t *testing.T) {
	p := testPlan(t)
	k := Kalender{Tage: 1 << 1, Von: testTag - 7, Bis: testTag + 7, Plus: []Datum{testTag + 2}, Minus: []Datum{testTag}} // nur dienstags
	if k.Aktiv(testTag) || !k.Aktiv(testTag+7) || !k.Aktiv(testTag+2) || k.Aktiv(testTag+1) {
		t.Fatal("Kalender: 06.10.2026 ist ein Dienstag, aber gestrichen; 08.10. zusätzlich; 13.10. regulär")
	}
	// Zeitumstellung am 25.10.2026: Mittag minus 12 h liegt um 01:00 Ortszeit des Vortags-Bezugs
	zone := p.Zone
	d := DatumAus(time.Date(2026, 10, 25, 0, 0, 0, 0, time.UTC))
	if got := time.Unix(d.Basis(zone)+int64(uhr(12, 0)), 0).In(zone); got.Hour() != 12 {
		t.Fatalf("12:00 am Tag der Zeitumstellung ergibt %s", got)
	}
	if len(p.Aktiv(testTag)) != 7 || p.Gueltig(testTag) != nil || p.Gueltig(testTag+60) == nil {
		t.Fatal("aktive Fahrten oder Gültigkeit")
	}
}

func TestZeitleisteStandUndIst(t *testing.T) {
	p := testPlan(t)
	z := NeueZeitleiste(testTag)
	basis := testTag.Basis(p.Zone)
	t1, t2 := uint32(zeit(p, 7, 50)), uint32(zeit(p, 8, 5))
	// t1: F1 an B1 (seq 2) +5 min; t2: C (seq 3) ausgelassen
	z.Fuege(p, "rt", 0, []uint32{2, 3}, []uint32{t1, t2}, []int64{zeit(p, 8, 15), 0}, []int64{zeit(p, 8, 15), 0}, []uint8{0, 1}, []uint8{0, 0})
	var l Lage
	z.Lage(p, 0, basis, t1-1, &l)
	if l.Echtzeit || l.An[1] != zeit(p, 8, 10) {
		t.Fatalf("vor der ersten Angabe Soll: %v", l.An)
	}
	z.Lage(p, 0, basis, t1, &l)
	if !l.Echtzeit || l.An[1] != zeit(p, 8, 15) || l.An[2] != zeit(p, 8, 35) || !l.Bedient[2] || l.Ab[0] != zeit(p, 8, 0) {
		t.Fatalf("Verspätung ab B1 und weitergereicht nach C: %v %v", l.An, l.Bedient)
	}
	z.Lage(p, 0, basis, Ist, &l)
	if l.Bedient[2] || !l.Bedient[1] {
		t.Fatalf("C ausgelassen im Ist: %v", l.Bedient)
	}
	if k, ok := z.BekanntAb(0, 2, t1, Ist); !ok || k != t2 {
		t.Fatalf("Auslassung bekannt ab %d, erwartet %d", k, t2)
	}
	if _, ok := z.BekanntAb(0, 1, 0, Ist); ok {
		t.Fatal("B1 war nie ausgelassen")
	}
	// erneutes Laden derselben Zeilen verdoppelt nichts; Ausfall der ganzen Fahrt
	z.Fuege(p, "rt", 0, []uint32{2}, []uint32{t1}, []int64{zeit(p, 8, 15)}, []int64{zeit(p, 8, 15)}, []uint8{0}, []uint8{0})
	z.Fuege(p, "rt", 0, []uint32{1, 99}, []uint32{t2 + 60, t2 + 60}, []int64{0, 0}, []int64{0, 0}, []uint8{0, 0}, []uint8{3, 3})
	if n, unpassend := z.Umfang(); n != 3 || unpassend != 1 {
		t.Fatalf("%d Änderungen, %d unpassend; erwartet 3 und 1", n, unpassend)
	}
	z.Lage(p, 0, basis, Ist, &l)
	if !l.Ausgefallen || l.Bedient[0] {
		t.Fatal("Fahrt ausgefallen")
	}
	if z.Stand("rt") != t2+60 {
		t.Fatalf("Stand der Quelle: %d", z.Stand("rt"))
	}
	var s Lage
	(*Zeitleiste)(nil).Lage(p, 0, basis, Ist, &s)
	if s.Echtzeit || s.An[2] != zeit(p, 8, 30) {
		t.Fatal("ohne Zeitleiste gilt das Soll")
	}
}

// Meldet der Feed nach dem Ende einer Fahrt die Zeiten des nächsten Laufs unter derselben Fahrt, zählen sie nicht:
// Die Fahrt war am Halt C schon vorbei, Anfang und Bahnhof können nicht später liegen (SWU Ulm, Dezember 2026).
// Auch spätere Abrufe gehören dann zum anderen Lauf. Eine wachsende Verspätung auf dem Weg bleibt.
func TestLageOhneFremdenLauf(t *testing.T) {
	p := testPlan(t)
	basis := testTag.Basis(p.Zone)
	z := NeueZeitleiste(testTag)
	// F1: A 8:00, B1 8:10, C 8:30. Um 8:06 A +5, um 8:20 B1 +10 (Prognose für jetzt), um 8:47 C +11 (vorbei)
	z.Fuege(p, "rt", 0, []uint32{1}, []uint32{uint32(zeit(p, 8, 6))}, []int64{0}, []int64{zeit(p, 8, 5)}, []uint8{0}, []uint8{0})
	z.Fuege(p, "rt", 0, []uint32{2}, []uint32{uint32(zeit(p, 8, 20))}, []int64{zeit(p, 8, 20)}, []int64{zeit(p, 8, 20)}, []uint8{0}, []uint8{0})
	z.Fuege(p, "rt", 0, []uint32{3}, []uint32{uint32(zeit(p, 8, 47))}, []int64{zeit(p, 8, 41)}, []int64{0}, []uint8{0}, []uint8{0})
	// um 9:15 der nächste Lauf: A 9:00, B1 9:10; um 9:35 dessen Ankunft in C (ein späterer Halt, für sich unauffällig)
	z.Fuege(p, "rt", 0, []uint32{1, 2}, []uint32{uint32(zeit(p, 9, 15)), uint32(zeit(p, 9, 15))}, []int64{0, zeit(p, 9, 10)}, []int64{zeit(p, 9, 0), zeit(p, 9, 10)}, []uint8{0, 0}, []uint8{0, 0})
	z.Fuege(p, "rt", 0, []uint32{3}, []uint32{uint32(zeit(p, 9, 35))}, []int64{zeit(p, 9, 30)}, []int64{0}, []uint8{0}, []uint8{0})
	var l Lage
	z.Lage(p, 0, basis, Ist, &l)
	if l.Ab[0] != zeit(p, 8, 5) || l.An[1] != zeit(p, 8, 20) || l.An[2] != zeit(p, 8, 41) {
		t.Fatalf("Ist: A ab %s, B an %s, C an %s", um(p, l.Ab[0]), um(p, l.An[1]), um(p, l.An[2]))
	}
	fremdeLaeufeErlaubt = true
	defer func() { fremdeLaeufeErlaubt = false }()
	z.Lage(p, 0, basis, Ist, &l)
	if l.An[2] == zeit(p, 8, 41) {
		t.Fatal("Gegenprobe: ohne die Regel müsste der fremde Lauf C verschieben")
	}
}
