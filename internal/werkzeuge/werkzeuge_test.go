package werkzeuge

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/oepnvnet/server/internal/einstellungen"
	"github.com/oepnvnet/server/internal/rohspeicher"
)

var tag = time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)

func einst(t *testing.T) einstellungen.Rohspeicher {
	dir := t.TempDir()
	return einstellungen.Rohspeicher{Pfad: filepath.Join(dir, "roh"), WoerterbuchPfad: filepath.Join(dir, "wb"), VollstandAbstand: einstellungen.Dauer(time.Hour), ZstdStufe: 3}
}

func fuelle(t *testing.T, e einstellungen.Rohspeicher, quelle string, d []rohspeicher.Datensatz) {
	t.Helper()
	k, _ := rohspeicher.NeuerKompressor(e.ZstdStufe, nil)
	s, err := rohspeicher.NeuerSchreiber(rohspeicher.SchreiberOptionen{Wurzel: e.Pfad, Quelle: quelle, Zerlegung: "keiner", VollstandAbstand: e.VollstandAbstand.D(), Kompressor: k})
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range d {
		if _, err := s.Schreibe(x); err != nil {
			t.Fatal(err)
		}
	}
	s.Schliesse()
}

func beispiel() []rohspeicher.Datensatz {
	h := tag.Add(10 * time.Hour)
	return []rohspeicher.Datensatz{
		{Zeit: h, Strom: "feed", Art: rohspeicher.ArtAntwort, Status: 200, Inhalt: []byte("version 1")},
		{Zeit: h.Add(10 * time.Second), Strom: "feed", Art: rohspeicher.ArtUnveraendert, Status: 304},
		{Zeit: h.Add(20 * time.Second), Strom: "feed", Art: rohspeicher.ArtAntwort, Status: 200, Inhalt: []byte("version 2")},
	}
}

func TestRohauszug(t *testing.T) {
	e := einst(t)
	fuelle(t, e, "q", beispiel())
	var b bytes.Buffer
	if err := Rohauszug(&b, e, "q", tag, "feed", time.Time{}); err != nil || b.String() != "version 2" {
		t.Fatalf("letzter Stand: %q, %v", b.String(), err)
	}
	b.Reset()
	if err := Rohauszug(&b, e, "q", tag, "feed", tag.Add(10*time.Hour+15*time.Second)); err != nil || b.String() != "version 1" {
		t.Fatalf("Stand um 10:00:15: %q, %v", b.String(), err)
	}
	b.Reset()
	if err := Rohauszug(&b, e, "q", tag, "", time.Time{}); err != nil || !strings.Contains(b.String(), "feed\t3") {
		t.Fatalf("Stromliste: %q, %v", b.String(), err)
	}
	if err := Rohauszug(&b, e, "q", tag, "fehlt", time.Time{}); err == nil || !strings.Contains(err.Error(), "Ohne -strom") {
		t.Fatalf("unbekannter Strom: %v", err)
	}
}

func TestRohbericht(t *testing.T) {
	e := einst(t)
	fuelle(t, e, "q", beispiel())
	var b bytes.Buffer
	if err := Rohbericht(&b, e, tag, tag); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "| q | 2026-10-05 | 3 | 2 | 1 | 0 |") {
		t.Fatalf("Bericht:\n%s", b.String())
	}
}

func TestTrainiereWoerterbuch(t *testing.T) {
	e := einst(t)
	var d []rohspeicher.Datensatz
	for i := 0; i < 1500; i++ {
		d = append(d, rohspeicher.Datensatz{Zeit: tag.Add(time.Duration(i) * time.Second), Strom: fmt.Sprintf("fchg/%d", 8000000+i%300), Art: rohspeicher.ArtAntwort, Status: 200,
			Inhalt: []byte(fmt.Sprintf(`<timetable station="Bahnhof %d"><s id="%d-2610051%03d-1"><ar ct="2610051%03d" cp="%d"/></s></timetable>`, i%300, i, i%1000, i%1000, i%14))})
	}
	fuelle(t, e, "iris", d)
	pfad, id, err := TrainiereWoerterbuch(e, "iris", tag, 8192, 2000)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(e.WoerterbuchPfad, fmt.Sprintf("iris-%d.dict", id))); err != nil {
		t.Fatalf("versioniertes Wörterbuch fehlt: %v", err)
	}
	if pfad != filepath.Join(e.WoerterbuchPfad, "iris.dict") {
		t.Fatalf("aktives Wörterbuch an %s", pfad)
	}
	if w, err := rohspeicher.LadeAktivesWoerterbuch(e.WoerterbuchPfad, "iris"); err != nil || w == nil {
		t.Fatalf("aktives Wörterbuch nicht ladbar: %v", err)
	}
}

func TestNachverdichteTag(t *testing.T) {
	e := einst(t)
	e.ZstdStufe = 1
	e.NachverdichtenStufe = 19
	fuelle(t, e, "q", beispiel())
	var b bytes.Buffer
	if err := Nachverdichte(&b, e, "q", tag); err != nil || !strings.Contains(b.String(), "nachverdichtet") {
		t.Fatalf("erster Lauf: %q, %v", b.String(), err)
	}
	b.Reset()
	if err := Nachverdichte(&b, e, "q", tag); err != nil || !strings.Contains(b.String(), "bereits") {
		t.Fatalf("zweiter Lauf: %q, %v", b.String(), err)
	}
	b.Reset()
	if err := Rohauszug(&b, e, "q", tag, "feed", time.Time{}); err != nil || b.String() != "version 2" {
		t.Fatalf("Inhalt nach dem Nachverdichten: %q, %v", b.String(), err)
	}
}
