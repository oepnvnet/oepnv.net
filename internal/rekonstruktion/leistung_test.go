package rekonstruktion

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/oepnvnet/server/internal/einstellungen"
)

func TestVerdraengeNachBudget(t *testing.T) {
	a := testAuskunft(t)
	jetzt := time.Now()
	tag := func(d Datum, zeilen int, alter time.Duration) {
		z := NeueZeitleiste(d)
		z.zeilen = zeilen
		a.tage[d], a.genutzt[d] = z, jetzt.Add(-alter)
	}
	a.tage, a.genutzt = map[Datum]*Zeitleiste{}, map[Datum]time.Time{}
	a.e.TageImSpeicher, a.e.EchtzeitMaxAenderungen = 7, 150
	tag(10, 100, time.Second) // großer laufender Tag, gerade benutzt
	tag(11, 1, time.Minute)   // kleine Tage, länger her
	tag(12, 1, 2*time.Minute)
	tag(9, 100, time.Hour) // großer Vortag, lange nicht benutzt
	a.verdraenge(12)
	if _, ok := a.tage[9]; ok || len(a.tage) != 3 || a.tage[10] == nil {
		t.Fatalf("der lange ungenutzte große Tag soll weichen, der laufende bleiben: %v", a.tage)
	}
	// Anzahl als zweite Grenze, mit anderem Wert als der Vorgabe
	a.e.TageImSpeicher = 2
	a.verdraenge(10)
	if len(a.tage) != 2 || a.tage[10] == nil || a.tage[11] == nil {
		t.Fatalf("zwei Tage, die zuletzt benutzten: %v", a.tage)
	}
}

func TestKarteLaedtNurNoetigeTage(t *testing.T) {
	a := testAuskunft(t)
	p := a.p
	a.tage, a.genutzt = map[Datum]*Zeitleiste{}, map[Datum]time.Time{}
	if _, err := a.Kartenlage(context.Background(), time.Unix(zeit(p, 8, 15), 0), true, verkehrAus("")); err != nil {
		t.Fatal(err)
	}
	d := DatumAus(time.Unix(zeit(p, 8, 15), 0).In(a.zone))
	if _, ok := a.tage[d+1]; ok {
		t.Fatalf("der Folgetag erreicht 08:15 nicht und soll nicht geladen werden: %v", a.tage)
	}
	if _, ok := a.tage[d]; !ok {
		t.Fatal("der Tag selbst fehlt")
	}
}

func TestKarteKurzeSchluesselUndNamen(t *testing.T) {
	a := testAuskunft(t)
	mitEchtzeitF1(t, a)
	p := a.p
	k, _ := a.Kartenlage(context.Background(), time.Unix(zeit(p, 8, 15), 0), true, verkehrAus(""))
	halte, kanten, _, _ := k.GeoJSON([4]float64{-180, -90, 180, 90}, 100, 0)
	h := halte["features"].([]any)[0].(map[string]any)["properties"].(map[string]any)
	if _, mitName := h["name"]; mitName || h["i"] == nil || h["k"] == nil || h["m"] == nil {
		t.Fatalf("Halt mit kurzen Schlüsseln ohne Namen: %v", h)
	}
	kk := kanten["features"].([]any)[0].(map[string]any)["properties"].(map[string]any)
	if kk["v"] == nil || kk["w"] == nil || kk["z"] == nil || kk["von"] != nil {
		t.Fatalf("Abschnitt mit Kennungen statt Namen: %v", kk)
	}
	srv := httptest.NewServer(a.Handler())
	defer srv.Close()
	var n map[string]string
	r, _ := srv.Client().Get(srv.URL + "/karte/namen?ids=B,unbekannt")
	json.NewDecoder(r.Body).Decode(&n)
	r.Body.Close()
	if r.StatusCode != 200 || n["B"] != "Bahnhof" || len(n) != 1 {
		t.Fatalf("Namen: %d %v", r.StatusCode, n)
	}
	a.e.KarteMaxObjekte = 1
	r, _ = srv.Client().Get(srv.URL + "/karte/namen?ids=A,B")
	r.Body.Close()
	if r.StatusCode != 400 {
		t.Fatalf("mehr Kennungen als karte_max_objekte: %d", r.StatusCode)
	}
}

func TestFahrplanAktivGleichzeitig(t *testing.T) {
	p := testPlan(t)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			p.Aktiv(testTag + Datum(i%4))
			p.Zeitraum()
		}(i)
	}
	wg.Wait()
	if von, bis := p.Zeitraum(); von >= bis {
		t.Fatalf("Zeitraum: %d bis %d", von, bis)
	}
}

func TestKartenlageParallelGleichSeriell(t *testing.T) {
	a := testAuskunft(t)
	p := a.p
	zp := time.Unix(zeit(p, 8, 15), 0)
	a.e.KarteRechenkerne = 1
	seriell, err := a.Kartenlage(context.Background(), zp, true, verkehrAus(""))
	if err != nil {
		t.Fatal(err)
	}
	a.karte.lagen = map[kartenSchluessel]*Kartenlage{} // Zwischenspeicher leeren
	a.e.KarteRechenkerne = 3
	parallel, err := a.Kartenlage(context.Background(), zp, true, verkehrAus(""))
	if err != nil || parallel == seriell {
		t.Fatalf("neu berechnet erwartet: %v", err)
	}
	if len(parallel.halte) != len(seriell.halte) || len(parallel.kanten) != len(seriell.kanten) {
		t.Fatalf("Anzahl: %d/%d gegen %d/%d", len(parallel.halte), len(parallel.kanten), len(seriell.halte), len(seriell.kanten))
	}
	for h, x := range seriell.halte {
		if y := parallel.halte[h]; y == nil || *y != *x {
			t.Fatalf("Halt %d: seriell %+v, parallel %+v", h, x, y)
		}
	}
	for s, x := range seriell.kanten {
		if y := parallel.kanten[s]; y == nil || !reflect.DeepEqual(*y, *x) {
			t.Fatalf("Abschnitt %v: seriell %+v, parallel %+v", s, x, y)
		}
	}
}

func TestKarteCacheControl(t *testing.T) {
	a := testAuskunft(t)
	srv := httptest.NewServer(a.Handler())
	defer srv.Close()
	jetzt := a.jetzt().In(a.zone)
	hole := func(z time.Time) string {
		r, err := srv.Client().Get(srv.URL + "/karte/lage?zeit=" + z.Format("2006-01-02T15:04"))
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		return r.Header.Get("Cache-Control")
	}
	a.e.KarteCacheFrisch, a.e.KarteCacheAlt = einstellungen.Dauer(45*time.Second), einstellungen.Dauer(20*time.Minute)
	if c := hole(jetzt); c != "public, max-age=45" {
		t.Fatalf("frische Lage: %q", c)
	}
	if c := hole(jetzt.Add(-a.e.VerspaetungPuffer.D() - time.Hour)); c != "public, max-age=1200" {
		t.Fatalf("ältere Lage: %q", c)
	}
}

func TestVorladen(t *testing.T) {
	a := testAuskunft(t)
	a.tage, a.genutzt = map[Datum]*Zeitleiste{}, map[Datum]time.Time{}
	a.vorladen(context.Background())
	if _, ok := a.tage[DatumAus(a.jetzt().In(a.zone))]; !ok {
		t.Fatalf("der laufende Tag soll im Speicher liegen: %v", a.tage)
	}
}

// Vorladen abgeschlossener Tage: die jüngsten bis auskunft.vorladen_tage, nur solange Platz im Speicher ist.
func TestVorladenAbgeschlosseneTage(t *testing.T) {
	p := testPlan(t)
	for _, f := range []struct {
		tage, imSpeicher int
		geladen          []Datum
		fehlt            []Datum
	}{
		{1, 7, []Datum{testTag}, []Datum{testTag - 1}},
		{2, 7, []Datum{testTag, testTag - 1}, nil},
		{0, 7, nil, []Datum{testTag}},
		{2, 1, nil, []Datum{testTag, testTag - 1}}, // kein Platz neben dem laufenden Tag
	} {
		e := testEinstellungen()
		e.VorladenTage, e.TageImSpeicher = f.tage, f.imSpeicher
		a, _ := NeueAuskunft(e, &testQuelle{p: p}, NeueGeo("http://127.0.0.1:1", "", "test", time.Second), slog.New(slog.NewTextHandler(io.Discard, nil)))
		a.jetzt = func() time.Time { return time.Unix(zeit(p, 12, 0)+86400, 0) }
		if err := a.Aktualisiere(context.Background()); err != nil {
			t.Fatal(err)
		}
		a.vorladen(context.Background())
		for _, d := range f.geladen {
			if a.tage[d] == nil {
				t.Errorf("%+v: %s soll geladen sein", f, d)
			}
		}
		for _, d := range f.fehlt {
			if a.tage[d] != nil {
				t.Errorf("%+v: %s soll fehlen", f, d)
			}
		}
		// vor gestern wird nicht mehr nachgeladen: Zuordnung und IRIS-Index sind frei; gestern bleibt offen
		if z := a.tage[testTag-1]; z != nil && !z.Abgeschlossen() {
			t.Errorf("%+v: %s soll abgeschlossen sein", f, testTag-1)
		}
		if z := a.tage[testTag]; z != nil && z.Abgeschlossen() {
			t.Errorf("%+v: %s (gestern) soll offen bleiben", f, testTag)
		}
	}
}
