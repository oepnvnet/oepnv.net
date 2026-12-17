package rohspeicher

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"testing"
	"time"
)

// zstdProgramm liefert das zstd-Programm für die Tests (FS_ZSTD oder Suchpfad).
func zstdProgramm(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("FS_ZSTD"); p != "" {
		return p
	}
	p, err := exec.LookPath("zstd")
	if err != nil {
		t.Skip("zstd-Programm fehlt (FS_ZSTD setzen); der Antwort-Abgleich packt damit")
	}
	return p
}

// antwortSegment schreibt ein Segment wie bei einem Echtzeit-Feed: viele Fahrten, je Abruf ändern sich in einigen
// davon wenige Bytes; dazu ein zweiter Strom, unveränderte, fehlerhafte und Betriebs-Datensätze.
func antwortSegment(t *testing.T, dir string) []Datensatz {
	t.Helper()
	s := neuerTestSchreiber(t, dir, "protobuf", time.Hour)
	fahrten := make([][]byte, 60)
	for i := range fahrten {
		fahrten[i] = zufall(t, 2000)
	}
	var alle []Datensatz
	alle = append(alle, Datensatz{Zeit: t0, Strom: "_betrieb", Art: ArtBetrieb, Meta: map[string]string{"ereignis": "start"}})
	for i := 0; i < 8; i++ {
		for j := 0; j < 12; j++ { // in 12 Fahrten ändern sich je zwei Bytes, etwa eine Prognose und ein Zeitstempel
			f := fahrten[(i*7+j)%len(fahrten)]
			f[10]++
			f[1500] ^= byte(i + 1)
		}
		z := t0.Add(time.Duration(i) * time.Minute)
		alle = append(alle,
			Datensatz{Zeit: z, Strom: "a", Art: ArtAntwort, Status: 200, Meta: map[string]string{"etag": "x"}, Inhalt: feed(t, fahrten)},
			Datensatz{Zeit: z.Add(time.Second), Strom: "b", Art: ArtAntwort, Status: 200, Inhalt: feed(t, [][]byte{zufall(t, 300), fahrten[0]})})
		if i == 3 {
			alle = append(alle, Datensatz{Zeit: z.Add(2 * time.Second), Strom: "a", Art: ArtUnveraendert, Status: 304},
				Datensatz{Zeit: z.Add(3 * time.Second), Strom: "b", Art: ArtFehler, Status: 503, Inhalt: []byte("Dienst nicht verfügbar")})
		}
	}
	for _, d := range alle {
		schreibe(t, s, d)
	}
	if err := s.Schliesse(); err != nil {
		t.Fatal(err)
	}
	return alle
}

func antwortOptionen(t *testing.T, dir, programm string, stufe int) AntwortOptionen {
	dek, _ := NeuerDekompressor(nil)
	komp, _ := NeuerKompressor(19, nil)
	return AntwortOptionen{Wurzel: dir, Quelle: "q", Tag: t0, Programm: programm, Stufe: stufe, Arbeit: t.TempDir(), Dek: dek.MitAntwortFenster(64), Komp: komp}
}

// Umwandeln, prüfen, ersetzen: kleiner als die Ablage nach Teilstücken, jeder Datensatz gleich, auch nur die Köpfe;
// ein zweiter Lauf und das Nachverdichten lassen das Segment in Ruhe.
func TestAntwortAbgleichRundreise(t *testing.T) {
	programm := zstdProgramm(t)
	dir := t.TempDir()
	erwartet := antwortSegment(t, dir)
	pfad := SegmentPfad(dir, "q", t0)
	vorher, nachher, err := LegeAntwortenAb(context.Background(), antwortOptionen(t, dir, programm, 9))
	if err != nil {
		t.Fatal(err)
	}
	if nachher*2 > vorher {
		t.Fatalf("Antwort-Abgleich spart zu wenig: %d → %d Byte", vorher, nachher)
	}
	dek, _ := NeuerDekompressor(nil)
	gelesen, err := liesAlle(t, pfad, dek.MitAntwortFenster(64))
	if err != nil {
		t.Fatal(err)
	}
	if len(gelesen) != len(erwartet) {
		t.Fatalf("%d Datensätze gelesen, erwartet %d", len(gelesen), len(erwartet))
	}
	for i := range erwartet {
		if !gleicherDatensatz(gelesen[i], erwartet[i]) {
			t.Fatalf("Datensatz %d weicht ab: %+v", i, gelesen[i])
		}
	}

	// nur Köpfe, ohne die Kette der Inhalte
	l, _ := OeffneSegment(pfad, dek)
	l.NurKopf()
	for i := range erwartet {
		d, teile, err := l.NaechsterTeile()
		if err != nil || teile != nil || d.Strom != erwartet[i].Strom || !d.Zeit.Equal(erwartet[i].Zeit) || d.Art != erwartet[i].Art {
			t.Fatalf("Kopf %d: %v %+v", i, err, d)
		}
	}
	if _, _, err := l.NaechsterTeile(); !errors.Is(err, io.EOF) {
		t.Fatalf("Ende erwartet: %v", err)
	}
	l.Schliesse()

	// kodierte Datensätze (Proben, Werkzeuge) und Leser, die nur Verweisziele merken
	l, _ = OeffneSegment(pfad, dek)
	if err := l.NurVerweisZiele(); err != nil {
		t.Fatal(err)
	}
	for range erwartet {
		if _, err := l.NaechsterRoh(); err != nil {
			t.Fatal(err)
		}
	}
	l.Schliesse()

	if _, _, err := LegeAntwortenAb(context.Background(), antwortOptionen(t, dir, programm, 9)); !errors.Is(err, ErrSchonAntwortAbgleich) {
		t.Fatalf("zweiter Lauf: %v", err)
	}
	komp, _ := NeuerKompressor(19, nil)
	if _, _, err := Verdichte(context.Background(), pfad, dek, komp); !errors.Is(err, ErrSchonVerdichtet) {
		t.Fatalf("Nachverdichten: %v", err)
	}
}

// Scheitert das zstd-Programm, bleibt das Segment unverändert und die Meldung nennt die Einstellung.
func TestAntwortAbgleichOhneProgramm(t *testing.T) {
	dir := t.TempDir()
	antwortSegment(t, dir)
	pfad := SegmentPfad(dir, "q", t0)
	vorher, _ := os.ReadFile(pfad)
	_, _, err := LegeAntwortenAb(context.Background(), antwortOptionen(t, dir, dir+"/fehlt/zstd", 9))
	if err == nil || !bytes.Contains([]byte(err.Error()), []byte("rohspeicher.antwort_programm")) {
		t.Fatalf("Fehler mit Hinweis erwartet: %v", err)
	}
	nachher, _ := os.ReadFile(pfad)
	if !bytes.Equal(vorher, nachher) {
		t.Fatal("Segment wurde verändert")
	}
	if _, err := os.Stat(pfad + ".neu"); !os.IsNotExist(err) {
		t.Fatal("Zwischendatei .neu ist liegen geblieben")
	}
}

// Zwei leere Antworten hintereinander im selben Strom: zstd 1.5.7 bricht mit --patch-from ab, wenn Bezug und
// Antwort leer sind (#18). Gegen eine leere vorige Antwort packt der Abgleich ohne Bezug.
func TestAntwortAbgleichZweiLeere(t *testing.T) {
	programm := zstdProgramm(t)
	dir := t.TempDir()
	s := neuerTestSchreiber(t, dir, "protobuf", time.Hour)
	alle := []Datensatz{
		{Zeit: t0, Strom: "a", Art: ArtAntwort, Status: 200, Inhalt: []byte("erste Antwort")},
		{Zeit: t0.Add(time.Minute), Strom: "a", Art: ArtAntwort, Status: 200},
		{Zeit: t0.Add(2 * time.Minute), Strom: "a", Art: ArtAntwort, Status: 200},
		{Zeit: t0.Add(3 * time.Minute), Strom: "a", Art: ArtAntwort, Status: 200, Inhalt: []byte("wieder etwas")},
	}
	for _, d := range alle {
		schreibe(t, s, d)
	}
	if err := s.Schliesse(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LegeAntwortenAb(context.Background(), antwortOptionen(t, dir, programm, 19)); err != nil {
		t.Fatal(err)
	}
	dek, _ := NeuerDekompressor(nil)
	gelesen, err := liesAlle(t, SegmentPfad(dir, "q", t0), dek.MitAntwortFenster(64))
	if err != nil || len(gelesen) != len(alle) {
		t.Fatalf("%d Datensätze, %v", len(gelesen), err)
	}
	for i := range alle {
		if !gleicherDatensatz(gelesen[i], alle[i]) {
			t.Fatalf("Datensatz %d weicht ab: %+v", i, gelesen[i])
		}
	}
}
