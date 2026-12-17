package rekonstruktion

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/oepnvnet/server/internal/einstellungen"
)

type faktenSpeicher struct {
	zeilen [][]any
	stand  map[Datum][2]int64 // bis, abgeschlossen
}

func (f *faktenSpeicher) FaktenStand(_ context.Context, d Datum) (int64, bool, error) {
	s := f.stand[d]
	return s[0], s[1] == 1, nil
}

func (f *faktenSpeicher) SchreibeFakten(_ context.Context, z [][]any) error {
	f.zeilen = append(f.zeilen, z...)
	return nil
}

func (f *faktenSpeicher) SetzeFaktenStand(_ context.Context, d Datum, _ string, bis int64, ab bool, _ uint64) error {
	x := int64(0)
	if ab {
		x = 1
	}
	f.stand[d] = [2]int64{bis, x}
	return nil
}

func (f *faktenSpeicher) LoescheFakten(_ context.Context, d Datum) error {
	var rest [][]any
	for _, z := range f.zeilen {
		if !z[0].(time.Time).Equal(d.Zeit()) {
			rest = append(rest, z)
		}
	}
	f.zeilen = rest
	delete(f.stand, d)
	return nil
}

func zeilenAm(f *faktenSpeicher, d Datum) int {
	n := 0
	for _, z := range f.zeilen {
		if z[0].(time.Time).Equal(d.Zeit()) {
			n++
		}
	}
	return n
}

// Neu schreiben: vorgemerkter Tag wird in der nächsten Runde gelöscht und vollständig neu geschrieben, ohne Doppelte.
func TestFaktenNeuSchreiben(t *testing.T) {
	a := testAuskunft(t)
	p := a.p
	ziel := &faktenSpeicher{stand: map[Datum][2]int64{}}
	e := einstellungen.Vorgaben().Editor
	e.AbTag = testTag.String()
	e.SchreibStapel = 3
	fs := NeuerFaktenschreiber(a, ziel, e, nil, nil)
	a.jetzt = func() time.Time { return time.Unix(zeit(p, 12, 0)+86400, 0) }
	if err := fs.Runde(context.Background()); err != nil {
		t.Fatal(err)
	}
	vorher := zeilenAm(ziel, testTag)
	if vorher == 0 || ziel.stand[testTag][1] != 1 {
		t.Fatalf("Testtag erst vollständig schreiben: %d Zeilen, Stand %v", vorher, ziel.stand[testTag])
	}
	if err := fs.SchreibeNeu(testTag - 1); err == nil || !strings.Contains(err.Error(), "editor.ab_tag") {
		t.Fatalf("Tag vor ab_tag: Fehler mit Hinweis erwartet, bekam %v", err)
	}
	var geloescht []string
	fs.BeiLoeschen(func(tag string) { geloescht = append(geloescht, tag) })
	if err := fs.SchreibeNeu(testTag); err != nil {
		t.Fatal(err)
	}
	if err := fs.Runde(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := zeilenAm(ziel, testTag); n != vorher || ziel.stand[testTag][1] != 1 {
		t.Fatalf("nach dem Neuschreiben %d Zeilen (vorher %d), Stand %v", n, vorher, ziel.stand[testTag])
	}
	if len(geloescht) != 1 || geloescht[0] != testTag.String() {
		t.Fatalf("gelöschter Tag an BeiLoeschen gemeldet: %v", geloescht)
	}
}

// Ohne Löschfähigkeit des Ziels lehnt der Faktenschreiber das Vormerken ab.
func TestFaktenNeuOhneLoescher(t *testing.T) {
	a := testAuskunft(t)
	e := einstellungen.Vorgaben().Editor
	fs := NeuerFaktenschreiber(a, struct{ Faktenziel }{&faktenSpeicher{stand: map[Datum][2]int64{}}}, e, nil, nil)
	if err := fs.SchreibeNeu(testTag); err == nil {
		t.Fatal("Fehler erwartet")
	}
}

// Route /fakten/neu: Grenze editor.neu_schreiben_max_tage (anderer Wert als die Vorgabe), Eingabefehler, Erfolg.
func TestFaktenNeuRoute(t *testing.T) {
	a := testAuskunft(t)
	e := einstellungen.Vorgaben().Editor
	e.AbTag = testTag.String()
	var z atomic.Pointer[Faktenschreiber]
	mux := http.NewServeMux()
	FaktenNeuRoute(&z, 2)(mux)
	frage := func(q string) (int, string) {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/fakten/neu?"+q, nil))
		return w.Code, w.Body.String()
	}
	if c, _ := frage("von=" + testTag.String()); c != http.StatusServiceUnavailable {
		t.Fatalf("ohne Faktenschreiber: %d", c)
	}
	z.Store(NeuerFaktenschreiber(a, &faktenSpeicher{stand: map[Datum][2]int64{}}, e, nil, nil))
	if c, b := frage("von=gestern"); c != http.StatusBadRequest || !strings.Contains(b, "JJJJ-MM-TT") {
		t.Fatalf("kein Tag: %d %s", c, b)
	}
	if c, b := frage("von=" + testTag.String() + "&bis=" + (testTag + 2).String()); c != http.StatusBadRequest || !strings.Contains(b, "höchstens 2") {
		t.Fatalf("drei Tage bei Grenze 2: %d %s", c, b)
	}
	if c, b := frage("von=" + testTag.String() + "&bis=" + (testTag + 1).String()); c != http.StatusAccepted || !strings.Contains(b, (testTag+1).String()) {
		t.Fatalf("zwei Tage: %d %s", c, b)
	}
}

func TestFaktenRunde(t *testing.T) {
	a := testAuskunft(t)
	p := a.p
	ziel := &faktenSpeicher{stand: map[Datum][2]int64{}}
	e := einstellungen.Vorgaben().Editor
	e.AbTag = testTag.String()
	e.SchreibStapel = 2 // kleine Stapel, anderer Wert als die Vorgabe
	fs := NeuerFaktenschreiber(a, ziel, e, nil, nil)
	// 9:00: nur Fahrten, die vor 6:00 (9:00 minus 3 h Puffer) enden, gelten als abgeschlossen
	a.jetzt = func() time.Time { return time.Unix(zeit(p, 9, 0), 0) }
	if err := fs.Runde(context.Background()); err != nil {
		t.Fatal(err)
	}
	vorher := len(ziel.zeilen)
	if ziel.stand[testTag][1] != 0 {
		t.Fatal("Tag noch offen")
	}
	// nächster Tag 12:00: der Testtag ist vorbei und wird abgeschlossen, keine Zeile doppelt
	a.jetzt = func() time.Time { return time.Unix(zeit(p, 12, 0)+86400, 0) }
	if err := fs.Runde(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ziel.stand[testTag][1] != 1 {
		t.Fatalf("Testtag abgeschlossen erwartet: %v", ziel.stand)
	}
	n := 0
	for _, f := range p.Aktiv(testTag) {
		s, e := p.Positionen(f)
		n += int(e - s)
	}
	gesehen := map[string]bool{}
	for _, z := range ziel.zeilen {
		if z[0].(time.Time).Equal(testTag.Zeit()) {
			k := fmt.Sprint(z[1], "/", z[2])
			if gesehen[k] {
				t.Fatalf("doppelt: %s", k)
			}
			gesehen[k] = true
		}
	}
	if len(gesehen) != n || vorher > n {
		t.Fatalf("%d Zeilen für den Testtag, erwartet %d (erste Runde %d)", len(gesehen), n, vorher)
	}
	// Neustart: neuer Schreiber, gleicher Stand → nichts Neues für den Testtag
	alt := len(ziel.zeilen)
	if err := NeuerFaktenschreiber(a, ziel, e, nil, nil).Runde(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, z := range ziel.zeilen[alt:] {
		if z[0].(time.Time).Equal(testTag.Zeit()) {
			t.Fatal("nach Neustart doppelt geschrieben")
		}
	}
	for _, z := range ziel.zeilen {
		if z[23] != "unbekannt" {
			t.Fatalf("ohne Grenzen Bundesland unbekannt: %v", z[23])
		}
	}
}

// Ein Tag schließt, sobald seine eigenen Fahrten vorbei sind; eine lange Fahrt an einem anderen Tag (Fernbus bis
// 68:55) hält ihn nicht offen. Puffer hier 1 h (anderer Wert als die Vorgabe).
func TestFaktenAbschlussJeTag(t *testing.T) {
	a := testAuskunft(t)
	p := a.p
	a.e.VerspaetungPuffer = einstellungen.Dauer(time.Hour)
	p.Kalender = append(p.Kalender, Kalender{ID: "morgen", Tage: 0x7f, Von: testTag + 1, Bis: testTag + 1})
	p.FuegeFahrt(Fahrt{ID: "FB", Linie: 0, Ziel: "Dorf", Kalender: 1}, []int32{0, 4}, []uint32{1, 2}, []int32{uhr(20, 0), uhr(68, 55)}, []int32{uhr(20, 0), uhr(68, 55)})
	hashes := make([]uint64, len(p.Fahrten))
	for i := range hashes {
		hashes[i] = uint64(1000 + i)
	}
	p.Indexe(hashes)
	if p.TagesEnde(testTag) != uhr(8, 55) || p.TagesEnde(testTag+1) != uhr(68, 55) {
		t.Fatalf("Ende: %d / %d", p.TagesEnde(testTag), p.TagesEnde(testTag+1))
	}
	if _, spaet := p.Zeitraum(); p.TagesEnde(testTag+40) != spaet {
		t.Fatal("ohne Fahrt am Tag gilt die späteste Ankunft aller Fahrten")
	}
	ziel := &faktenSpeicher{stand: map[Datum][2]int64{}}
	e := einstellungen.Vorgaben().Editor
	e.AbTag = testTag.String()
	fs := NeuerFaktenschreiber(a, ziel, e, nil, nil)
	a.jetzt = func() time.Time { return time.Unix(zeit(p, 9, 50), 0) } // 8:50 nach Abzug des Puffers: F6 (8:55) läuft
	if err := fs.Runde(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ziel.stand[testTag][1] != 0 {
		t.Fatal("Testtag vor dem Ende von F6 offen erwartet")
	}
	a.jetzt = func() time.Time { return time.Unix(zeit(p, 10, 0), 0) }
	if err := fs.Runde(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ziel.stand[testTag][1] != 1 {
		t.Fatalf("Testtag um 10:00 abgeschlossen erwartet: %v", ziel.stand)
	}
}

// verdichtungsSpeicher zeichnet auf, welche Tage der Faktenschreiber verdichten lässt.
type verdichtungsSpeicher struct {
	*faktenSpeicher
	fehlend []Datum
	voll    []Datum // Verdichte: alle Tabellen des Tages neu
}

func (v *verdichtungsSpeicher) Verdichte(_ context.Context, d Datum) error {
	v.voll = append(v.voll, d)
	return nil
}

func (v *verdichtungsSpeicher) UnverdichteteTage(context.Context) ([]Datum, error) {
	return v.fehlend, nil
}

// mitFehlenden ergänzt VerdichteFehlende: nur Tabellen ohne Zeilen des Tages.
type mitFehlenden struct {
	*verdichtungsSpeicher
	nur []Datum
}

func (m *mitFehlenden) VerdichteFehlende(_ context.Context, d Datum) error {
	m.nur = append(m.nur, d)
	return nil
}

// Beim Nachholen unverdichteter Tage (erster Start, neue verdichtete Tabelle) baut der Schreiber nur die fehlenden
// Tabellen; bietet das Ziel das nicht an, bleibt es beim vollständigen Verdichten.
func TestFaktenNachholenVerdichtung(t *testing.T) {
	e := einstellungen.Vorgaben().Editor
	e.AbTag = testTag.String()
	e.Verdichten = true
	alt := testTag - 3
	tage := []Datum{alt, alt + 1}

	a := testAuskunft(t)
	a.jetzt = func() time.Time { return time.Unix(zeit(a.p, 9, 0), 0) }
	ziel := &mitFehlenden{verdichtungsSpeicher: &verdichtungsSpeicher{faktenSpeicher: &faktenSpeicher{stand: map[Datum][2]int64{}}, fehlend: tage}}
	if err := NeuerFaktenschreiber(a, ziel, e, nil, nil).Runde(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(ziel.nur) != fmt.Sprint(tage) {
		t.Fatalf("erwartet VerdichteFehlende für %v, gelesen %v", tage, ziel.nur)
	}
	for _, d := range ziel.voll {
		for _, x := range tage {
			if d == x {
				t.Fatalf("nachgeholter Tag %s wurde vollständig neu verdichtet", d)
			}
		}
	}

	a2 := testAuskunft(t)
	a2.jetzt = func() time.Time { return time.Unix(zeit(a2.p, 9, 0), 0) }
	ohne := &verdichtungsSpeicher{faktenSpeicher: &faktenSpeicher{stand: map[Datum][2]int64{}}, fehlend: tage}
	if err := NeuerFaktenschreiber(a2, ohne, e, nil, nil).Runde(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(ohne.voll) < len(tage) || ohne.voll[0] != tage[0] || ohne.voll[1] != tage[1] {
		t.Fatalf("ohne VerdichteFehlende erwartet vollständiges Verdichten von %v, gelesen %v", tage, ohne.voll)
	}
}
