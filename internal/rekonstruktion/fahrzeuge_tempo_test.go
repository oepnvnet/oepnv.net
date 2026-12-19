package rekonstruktion

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/oepnvnet/server/internal/gleise"
)

// Kacheln und eine Fahrt nennen je Verlauf das Tempo aus der Streckendatei, in Fahrtrichtung; ein Verlauf ohne Tempo
// (Luftlinie) hat keines.
func TestFahrzeugTempoInKachelUndFahrt(t *testing.T) {
	pfad := filepath.Join(t.TempDir(), "strecken.json.gz")
	knick := gleise.Kodiere([]gleise.Punkt{{52.1, 13.0}, {52.15, 13.05}, {52.2, 13.0}})
	if err := gleise.Schreibe(pfad, &gleise.Datei{Fassung: gleise.Fassung, Toleranzen: []float64{10, 100, 500}, Strecken: []gleise.Strecke{
		{Von: "B", Nach: "C", Meter: 13000, Stufen: []string{knick, knick, knick}, Tempo: []int{3000, 50, 10000, 100}}}}); err != nil {
		t.Fatal(err)
	}
	a := fahrzeugAuskunft(t, pfad, 8, 20)
	kachel := func(h, m int, lat, lon float64) fzKachelAus {
		var k fzKachelAus
		x, y := kachelXY(10, lat, lon)
		frage(t, a, fmt.Sprintf("/karte/fahrzeuge/10/%d/%d?zeit=%s", x, y, url.QueryEscape(time.Unix(zeit(a.p, h, m), 0).Format(time.RFC3339))), &k)
		return k
	}
	weg := func(k fzKachelAus, linie string) fzWegAus {
		for _, f := range k.Fahrzeuge {
			if f.Linie == linie {
				return k.Wege[f.Beine[0].Weg]
			}
		}
		t.Fatalf("%s fehlt in der Kachel", linie)
		return fzWegAus{}
	}
	if w := weg(kachel(8, 20, 52.15, 13.05), "RE1"); !slices.Equal(w.Tempo, []int{3000, 50, 10000, 100}) {
		t.Fatalf("RE1 B→C: Tempo wie in der Datei erwartet, %v", w.Tempo)
	}
	// F7 fährt C → B2: dieselbe Strecke rückwärts
	k := kachel(8, 40, 52.15, 13.05)
	if w := weg(k, "RB7"); !slices.Equal(w.Tempo, []int{10000, 100, 3000, 50}) {
		t.Fatalf("Gegenrichtung C→B: Tempo umgedreht erwartet, %v", w.Tempo)
	}
	var d FahrzeugDetail
	frage(t, a, "/karte/fahrzeug?id="+a.p.fahrzeugID(testTag, 0)+"&zoom=12&zeit="+url.QueryEscape(time.Unix(zeit(a.p, 8, 20), 0).Format(time.RFC3339)), &d)
	if len(d.Wege) != 2 || d.Wege[0].Tempo != nil || !slices.Equal(d.Wege[1].Tempo, []int{3000, 50, 10000, 100}) {
		t.Fatalf("Fahrt F1: A→B ohne Tempo (Luftlinie), B→C mit: %+v", d.Wege)
	}
}

func TestPackeTempo(t *testing.T) {
	n := &wegNetz{schluessel: []uint64{paarSchluessel(1, 2), paarSchluessel(4, 3)}}
	n.tempoGrenzen = []uint32{0}
	n.tempo = packeTempo(nil, []int{40, 30, 300, 50, 100000, 100})
	n.tempoGrenzen = append(n.tempoGrenzen, uint32(len(n.tempo)))
	n.tempo = packeTempo(n.tempo, []int{10, 30, 5}) // unvollständig: ohne Tempo
	n.tempoGrenzen = append(n.tempoGrenzen, uint32(len(n.tempo)))
	if l, ok := n.laeufe(1, 2, nil); !ok || len(l) != 3 || l[2] != (gleise.Lauf{Meter: 100000, Kmh: 100}) {
		t.Fatalf("1→2: %v %v", l, ok)
	}
	if l, ok := n.laeufe(2, 1, nil); !ok || l[0].Kmh != 100 || l[2].Kmh != 30 {
		t.Fatalf("2→1 rückwärts: %v %v", l, ok)
	}
	if l, ok := n.laeufe(3, 4, []gleise.Lauf{{Meter: 1, Kmh: 9}}); ok || len(l) != 1 {
		t.Fatalf("3→4 ohne Tempo: %v %v", l, ok)
	}
	if 9 != len(n.tempo) { // 40, 300 und 100000 als uvarint: 1 + 2 + 3 Byte, dazu 3 Byte km/h
		t.Fatalf("gepackt %d Byte", len(n.tempo))
	}
}

// Abschnitte aus dem Fahrplan wie aus ClickHouse: je Paar von Stationen einmal, mit den Bahnsteigen der meisten Fahrten.
func TestGleisAbschnitte(t *testing.T) {
	p := testPlan(t)
	ab := p.GleisAbschnitte([]string{"zug"}, false)
	var paare []string
	for _, a := range ab {
		paare = append(paare, a.Von+"-"+a.Nach)
	}
	// Züge: F1 A–B1–C, F2 B2–D, F5 A–C, F7 C–B2 (gleiche Stationen wie B1–C); S-Bahn F3 und Busse zählen nicht
	if !slices.Equal(paare, []string{"A-B", "A-C", "B-C", "B-D"}) {
		t.Fatalf("Paare %v", paare)
	}
	if bc := ab[2]; bc.VonP != (gleise.Punkt{52.1, 13.0}) || !slices.Equal(bc.Typen, []uint16{2}) {
		t.Fatalf("B–C ab Bahnsteig B1 (gleich viele Fahrten, kleinerer Index): %+v", bc)
	}
	// je Richtung: C → B (F7) bekommt einen eigenen Abschnitt
	var richtung []string
	for _, a := range p.GleisAbschnitte([]string{"zug"}, true) {
		richtung = append(richtung, a.Von+"-"+a.Nach)
	}
	if !slices.Equal(richtung, []string{"A-B", "A-C", "B-C", "B-D", "C-B"}) {
		t.Fatalf("je Richtung: %v", richtung)
	}
	if len(p.GleisAbschnitte([]string{"bus"}, false)) != 1 {
		t.Fatal("Busse: nur E–D")
	}
}

// Hat die Gegenrichtung einen eigenen Verlauf (Einbahnstraße, andere Fahrbahn), nimmt die Karte ihn statt des
// umgedrehten der Hinrichtung.
func TestFahrzeugEigenerRueckweg(t *testing.T) {
	pfad := filepath.Join(t.TempDir(), "strecken.json.gz")
	hin := gleise.Kodiere([]gleise.Punkt{{52.1, 13.0}, {52.15, 13.05}, {52.2, 13.0}})
	rueck := gleise.Kodiere([]gleise.Punkt{{52.2, 13.0}, {52.15, 12.95}, {52.1, 13.0}})
	if err := gleise.Schreibe(pfad, &gleise.Datei{Fassung: gleise.Fassung, Toleranzen: []float64{10, 100, 500}, Strecken: []gleise.Strecke{
		{Von: "B", Nach: "C", Meter: 13000, Stufen: []string{hin, hin, hin}, Tempo: []int{3000, 50, 10000, 100}},
		{Von: "C", Nach: "B", Meter: 13100, Stufen: []string{rueck, rueck, rueck}, Tempo: []int{100, 30, 13000, 80}}}}); err != nil {
		t.Fatal(err)
	}
	a := fahrzeugAuskunft(t, pfad, 8, 20)
	if f := findeFahrzeug(stand(t, a, 8, 20, 0), 0); f == nil || !nahe(f.lon, 13.05) { // RE1 B → C über Osten
		t.Fatalf("RE1 B→C auf dem Hinweg (Knick bei 13,05) erwartet: %+v", f)
	}
	if g := findeFahrzeug(stand(t, a, 8, 40, 0), 6); g == nil || !nahe(g.lon, 12.95) { // RB7 C → B2 über Westen
		t.Fatalf("RB7 C→B auf dem eigenen Rückweg (Knick bei 12,95) erwartet: %+v", g)
	}
	var k fzKachelAus
	x, y := kachelXY(10, 52.15, 12.95)
	frage(t, a, fmt.Sprintf("/karte/fahrzeuge/10/%d/%d?zeit=%s", x, y, url.QueryEscape(time.Unix(zeit(a.p, 8, 40), 0).Format(time.RFC3339))), &k)
	for _, f := range k.Fahrzeuge {
		if f.Linie == "RB7" && !slices.Equal(k.Wege[f.Beine[0].Weg].Tempo, []int{100, 30, 13000, 80}) {
			t.Fatalf("RB7: Tempo des eigenen Rückwegs erwartet, %v", k.Wege[f.Beine[0].Weg].Tempo)
		}
	}
}

// Liegen die Streckendateien nicht vor (leerer Ordner des zweiten Stapels), läuft die Karte mit Luftlinien weiter: Kacheln
// und eine Fahrt antworten, ohne Tempo; der Download der Streckendatei meldet, dass sie fehlt.
func TestFahrzeugOhneStreckendateien(t *testing.T) {
	p := testPlan(t)
	e := testEinstellungen()
	ordner := t.TempDir()
	e.KarteStreckenDatei, e.KarteStrassenDatei = filepath.Join(ordner, "strecken.json.gz"), filepath.Join(ordner, "strassen", "strassen.json.gz")
	a, err := NeueAuskunft(e, &testQuelle{p: p}, NeueGeo("http://127.0.0.1:1", "", "test", time.Second), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	a.jetzt = func() time.Time { return time.Unix(zeit(p, 8, 20), 0) }
	if err := a.Aktualisiere(context.Background()); err != nil {
		t.Fatal(err)
	}
	var k fzKachelAus
	x, y := kachelXY(10, 52.15, 13.0)
	frage(t, a, fmt.Sprintf("/karte/fahrzeuge/10/%d/%d", x, y), &k)
	if len(k.Fahrzeuge) == 0 {
		t.Fatal("ohne Streckendateien keine Fahrzeuge in der Kachel")
	}
	for _, w := range k.Wege {
		if w.Art != wegLuftlinie || w.Tempo != nil {
			t.Fatalf("ohne Streckendateien Luftlinie ohne Tempo erwartet: %+v", w)
		}
	}
	var d FahrzeugDetail
	frage(t, a, "/karte/fahrzeug?id="+a.p.fahrzeugID(testTag, 0)+"&zoom=12", &d)
	if len(d.Wege) != 2 {
		t.Fatalf("Fahrt ohne Streckendateien: %+v", d.Wege)
	}
	w := httptest.NewRecorder()
	a.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/karte/strecken-odbl.json.gz", nil))
	if w.Code != 503 {
		t.Fatalf("Download ohne Datei: 503 erwartet, %d", w.Code)
	}
}
