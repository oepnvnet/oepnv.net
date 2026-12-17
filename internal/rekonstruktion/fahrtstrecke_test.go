package rekonstruktion

import (
	"compress/gzip"
	"context"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Die Länge einer Fahrt folgt der Streckendatei, wo sie das Paar von Stationen kennt (Bahnsteige B1 und B2 gehören
// zur Station B), sonst der Luftlinie; die Auskunft findet sie über den Hash der trip_id.
func TestFahrtStrecke(t *testing.T) {
	p := testPlan(t)
	ordner := t.TempDir()
	datei := filepath.Join(ordner, "strecken.json.gz")
	f, _ := os.Create(datei)
	g := gzip.NewWriter(f)
	io.WriteString(g, `{"lizenz":"ODbL","strecken":[{"von":"A","nach":"B","meter":15000,"stufen":["abc"]},{"von":"X","nach":"Y","meter":1}]}`)
	g.Close()
	f.Close()
	e := testEinstellungen()
	e.KarteStreckenDatei, e.KarteStrassenDatei = datei, filepath.Join(ordner, "fehlt.json.gz")
	a, _ := NeueAuskunft(e, &testQuelle{p: p}, NeueGeo("http://127.0.0.1:1", "", "test", time.Second), slog.New(slog.NewTextHandler(io.Discard, nil)))
	a.jetzt = func() time.Time { return time.Unix(zeit(p, 12, 0), 0) }
	if err := a.Aktualisiere(context.Background()); err != nil {
		t.Fatal(err)
	}
	if a.StreckenBereit() { // die erste Frage beginnt das Rechnen im Hintergrund
		t.Fatal("bereit, bevor gerechnet ist")
	}
	for !a.StreckenBereit() {
		time.Sleep(5 * time.Millisecond)
	}
	luft := func(x, y string) float64 {
		h0, h1 := p.Halte[p.HaltNach[x]], p.Halte[p.HaltNach[y]]
		return entfernung(h0.Lat, h0.Lon, h1.Lat, h1.Lon)
	}
	// F1 (Hash 1000): A → B1 auf dem Gleis (15 km), B1 → C Luftlinie; 8:00 bis 8:30
	s, ok := a.FahrtStrecke(1000)
	if !ok || s.WegMeter != 15000 || math.Abs(s.Meter-15000-luft("B1", "C")) > 1 || s.DauerS != 30*60 {
		t.Fatalf("F1: %+v %v, Luftlinie B1–C %.0f m", s, ok, luft("B1", "C"))
	}
	// F7 (Hash 1006): C → B2 nur Luftlinie
	if s, ok := a.FahrtStrecke(1006); !ok || s.WegMeter != 0 || math.Abs(s.Meter-luft("C", "B2")) > 1 {
		t.Fatalf("F7: %+v", s)
	}
	if _, ok := a.FahrtStrecke(4711); ok {
		t.Fatal("unbekannte Fahrt hat eine Länge")
	}
}
