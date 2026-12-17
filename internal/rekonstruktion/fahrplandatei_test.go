package rekonstruktion

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"
	"time"
)

func TestFahrplanDateiHinUndZurueck(t *testing.T) {
	p := testPlan(t)
	p.Kalender[0].Plus, p.Kalender[0].Minus = []Datum{testTag + 40}, []Datum{testTag + 1, testTag + 2}
	p.Linien[1].Betreiber = "Bahn"
	p.Fahrten[2].Nummer, p.Fahrten[3].OhneSollzeiten = "4711", true
	p.ohneSollzeiten, p.eigenePositionen = 1, 2
	for _, kompression := range []string{"aus", "standard"} {
		var b bytes.Buffer
		if err := schreibeFahrplanDatei(&b, p, 42, kompression); err != nil {
			t.Fatal(err)
		}
		q, err := liesFahrplanDatei(bytes.NewReader(b.Bytes()), p.Quelle, p.Version, 42, p.Zone)
		if err != nil {
			t.Fatalf("%s: %v", kompression, err)
		}
		for _, x := range []struct {
			name     string
			alt, neu any
		}{{"Halte", p.Halte, q.Halte}, {"Linien", p.Linien, q.Linien}, {"Kalender", p.Kalender, q.Kalender}, {"Fahrten", p.Fahrten, q.Fahrten},
			{"Start", p.Start, q.Start}, {"Ende", p.Ende, q.Ende}, {"HaltIdx", p.HaltIdx, q.HaltIdx}, {"Seq", p.Seq, q.Seq},
			{"An", p.An, q.An}, {"Ab", p.Ab, q.Ab}, {"fahrtHash", p.fahrtHash, q.fahrtHash}, {"HaltNach", p.HaltNach, q.HaltNach}} {
			if !reflect.DeepEqual(x.alt, x.neu) {
				t.Fatalf("%s: %s weicht ab:\n%v\n%v", kompression, x.name, x.alt, x.neu)
			}
		}
		if q.OhneSollzeiten() != 1 || q.eigenePositionen != 2 {
			t.Fatalf("Zähler fehlen: %d %d", q.OhneSollzeiten(), q.eigenePositionen)
		}
		if f, ok := q.FahrtNachHash(1003); !ok || f != 3 {
			t.Fatalf("Fahrt nach Hash: %d %v", f, ok)
		}
	}
}

func TestFahrplanDateiPasstNichtOderKaputt(t *testing.T) {
	p := testPlan(t)
	var b bytes.Buffer
	if err := schreibeFahrplanDatei(&b, p, 7, "standard"); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		quelle, version string
		abdruck         uint64
	}{{p.Quelle, "neu", 7}, {"andere", p.Version, 7}, {p.Quelle, p.Version, 8}} {
		if _, err := liesFahrplanDatei(bytes.NewReader(b.Bytes()), x.quelle, x.version, x.abdruck, p.Zone); !errors.Is(err, errFahrplanDateiPasstNicht) {
			t.Fatalf("%+v: soll nicht passen, Fehler %v", x, err)
		}
	}
	var roh bytes.Buffer
	schreibeFahrplanDatei(&roh, p, 7, "aus")
	kaputt := bytes.Clone(roh.Bytes())
	kaputt[len(kaputt)-20] ^= 0xff
	if _, err := liesFahrplanDatei(bytes.NewReader(kaputt), p.Quelle, p.Version, 7, p.Zone); err == nil || errors.Is(err, errFahrplanDateiPasstNicht) {
		t.Fatalf("beschädigte Datei soll als beschädigt auffallen: %v", err)
	}
	if _, err := liesFahrplanDatei(bytes.NewReader(roh.Bytes()[:roh.Len()/2]), p.Quelle, p.Version, 7, p.Zone); err == nil {
		t.Fatal("abgeschnittene Datei soll scheitern")
	}
}

// zaehlQuelle zählt, wie oft der Fahrplan aus der Quelle kommt.
type zaehlQuelle struct {
	testQuelle
	fahrplaene int
}

func (q *zaehlQuelle) LadeFahrplan(ctx context.Context, quelle, version string, zone *time.Location) (*Fahrplan, error) {
	q.fahrplaene++
	return q.testQuelle.LadeFahrplan(ctx, quelle, version, zone)
}

func TestAuskunftLiestFahrplanAusDatei(t *testing.T) {
	ordner := t.TempDir()
	e := testEinstellungen()
	e.TagDateien, e.FahrplanQuelle = ordner, "delfi_gtfs"
	starte := func(q *zaehlQuelle) *Auskunft {
		a, err := NeueAuskunft(e, q, NeueGeo("http://127.0.0.1:1", "", "test", time.Second), slog.New(slog.NewTextHandler(io.Discard, nil)))
		if err != nil {
			t.Fatal(err)
		}
		if err := a.Aktualisiere(context.Background()); err != nil {
			t.Fatal(err)
		}
		a.tagDateienLaufen.Wait()
		return a
	}
	erste := &zaehlQuelle{testQuelle: testQuelle{p: testPlan(t)}}
	starte(erste)
	if erste.fahrplaene != 1 {
		t.Fatalf("der erste Start lädt aus der Quelle: %d", erste.fahrplaene)
	}
	if _, err := os.Stat(ordner + "/fahrplan-" + e.FahrplanQuelle + fahrplanDateiEndung); err != nil {
		t.Fatalf("Fahrplandatei fehlt: %v", err)
	}
	zweite := &zaehlQuelle{testQuelle: testQuelle{p: testPlan(t)}}
	a := starte(zweite)
	if zweite.fahrplaene != 0 || a.p == nil || len(a.p.Fahrten) != 7 {
		t.Fatalf("der zweite Start liest die Datei: %d Ladungen aus der Quelle", zweite.fahrplaene)
	}
	// neue Version: wieder aus der Quelle, und die Datei folgt
	neu := testPlan(t)
	neu.Version = "test2"
	dritte := &zaehlQuelle{testQuelle: testQuelle{p: neu}}
	starte(dritte)
	if dritte.fahrplaene != 1 {
		t.Fatalf("neue Version kommt aus der Quelle: %d", dritte.fahrplaene)
	}
	vierte := &zaehlQuelle{testQuelle: testQuelle{p: neu}}
	if starte(vierte); vierte.fahrplaene != 0 {
		t.Fatal("die Datei der neuen Version gilt beim nächsten Start")
	}
	// andere Vorbereitung: aus der Quelle
	e.SollzeitenMindesthalte++
	fuenfte := &zaehlQuelle{testQuelle: testQuelle{p: neu}}
	if starte(fuenfte); fuenfte.fahrplaene != 1 {
		t.Fatal("andere Einstellungen der Vorbereitung laden aus der Quelle")
	}
}

func TestBereitErstMitFahrplanUndTagen(t *testing.T) {
	p := testPlan(t)
	a, err := NeueAuskunft(testEinstellungen(), &testQuelle{p: p}, NeueGeo("http://127.0.0.1:1", "", "test", time.Second), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	a.jetzt = func() time.Time { return time.Unix(zeit(p, 8, 15), 0) }
	srv := httptest.NewServer(a.OeffentlicherHandler())
	defer srv.Close()
	frage := func() (int, map[string]any) {
		r, err := srv.Client().Get(srv.URL + "/bereit")
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		var m map[string]any
		json.NewDecoder(r.Body).Decode(&m)
		if r.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("Cache-Control %q", r.Header.Get("Cache-Control"))
		}
		return r.StatusCode, m
	}
	if s, m := frage(); s != 503 || m["bereit"] != false {
		t.Fatalf("ohne Fahrplan: %d %v", s, m)
	}
	if err := a.Aktualisiere(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s, m := frage(); s != 503 || len(m["fehlt"].([]any)) == 0 {
		t.Fatalf("Fahrplan da, Echtzeit für jetzt fehlt: %d %v", s, m)
	}
	a.vorladen(context.Background())
	if s, m := frage(); s != 200 || m["bereit"] != true {
		t.Fatalf("nach dem Vorladen bereit: %d %v", s, m)
	}
}

// packeTexte ändert keinen Text, nur wo er liegt.
func TestPackeTexteGleicheWerte(t *testing.T) {
	p := testPlan(t)
	p.Linien[0].Betreiber = "Bahn"
	vorher := testPlan(t)
	vorher.Linien[0].Betreiber = "Bahn"
	p.packeTexte()
	if !reflect.DeepEqual(p.Halte, vorher.Halte) || !reflect.DeepEqual(p.Linien, vorher.Linien) || !reflect.DeepEqual(p.Fahrten, vorher.Fahrten) ||
		!reflect.DeepEqual(p.Kalender, vorher.Kalender) || !reflect.DeepEqual(p.HaltNach, vorher.HaltNach) {
		t.Fatal("Texte nach dem Packen verändert")
	}
}
