package quellen

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/oepnvnet/server/internal/abruf"
	"github.com/oepnvnet/server/internal/einstellungen"
)

var ctx = context.Background()

type testHoler struct {
	antworten map[string]abruf.Ergebnis
	aufrufe   []string
}

func (h *testHoler) Hole(_ context.Context, a abruf.Anfrage) (abruf.Ergebnis, error) {
	h.aufrufe = append(h.aufrufe, a.URL)
	e, ok := h.antworten[a.URL]
	if !ok {
		return abruf.Ergebnis{}, &abruf.Fehler{Art: abruf.FehlerAnfrage, Meldung: "unbekannt: " + a.URL}
	}
	return e, nil
}

const stadaJSON = `{"total":3,"result":[
 {"name":"A","evaNumbers":[{"number":8000001,"isMain":true},{"number":8000099,"isMain":false}]},
 {"name":"B","evaNumbers":[{"number":8000002,"isMain":true}]},
 {"name":"C","evaNumbers":[{"number":8000003,"isMain":true}]}]}`

func irisEinst() einstellungen.Quelle {
	q := einstellungen.Vorgaben().Quellen["iris"]
	q.Aktiv = true
	q.BasisURL = "https://iris.test/v1"
	q.StadaURL = "https://stada.test/stations"
	q.Bahnhofsliste = []string{"stada"}
	q.Zugang = "db"
	q.ProTakt = 2
	q.PlanVorlaufStunden = 1
	return q
}

func stroeme(a []abruf.Anfrage) []string {
	s := make([]string, len(a))
	for i := range a {
		s[i] = a[i].Strom
	}
	return s
}

func TestEinfachLiefertAlleURLs(t *testing.T) {
	e := einstellungen.NeueQuelleVorlage()
	e.URLs = []string{"https://a.test/1.pb", "https://a.test/2.pb"}
	e.Zugang = "db"
	a, err := NeuEinfach(e).Anfragen(ctx, time.Now())
	if err != nil || len(a) != 2 || a[1].URL != "https://a.test/2.pb" || a[1].Strom != "https://a.test/2.pb" || a[0].Zugang != "db" {
		t.Fatalf("%+v, %v", a, err)
	}
}

func TestLeseStadaNimmtHauptnummern(t *testing.T) {
	eva, err := LeseStada([]byte(stadaJSON))
	if err != nil || strings.Join(eva, ",") != "8000001,8000002,8000003" {
		t.Fatalf("%v, %v", eva, err)
	}
	if _, err := LeseStada([]byte("<html>")); err == nil || !strings.Contains(err.Error(), "StaDa") {
		t.Fatalf("kaputte Antwort soll verständlich scheitern: %v", err)
	}
}

func TestIRISRotiertUeberStadaBahnhoefe(t *testing.T) {
	h := &testHoler{antworten: map[string]abruf.Ergebnis{"https://stada.test/stations": {Status: 200, Inhalt: []byte(stadaJSON)}}}
	q := NeuIRIS(irisEinst(), h)
	jetzt := time.Date(2026, 10, 5, 10, 30, 0, 0, time.UTC) // 12:30 in Berlin

	a1, err := q.Anfragen(ctx, jetzt)
	if err != nil {
		t.Fatal(err)
	}
	want := "fchg/8000001,plan/8000001/261005/12,plan/8000001/261005/13,fchg/8000002,plan/8000002/261005/12,plan/8000002/261005/13"
	if got := strings.Join(stroeme(a1), ","); got != want {
		t.Fatalf("erster Takt:\n%s\nerwartet:\n%s", got, want)
	}
	if a1[0].URL != "https://iris.test/v1/fchg/8000001" || a1[1].URL != "https://iris.test/v1/plan/8000001/261005/12" || a1[0].Zugang != "db" {
		t.Fatalf("URLs falsch: %+v", a1[:2])
	}

	a2, err := q.Anfragen(ctx, jetzt.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	want = "fchg/8000003,plan/8000003/261005/12,plan/8000003/261005/13,fchg/8000001"
	if got := strings.Join(stroeme(a2), ","); got != want {
		t.Fatalf("zweiter Takt:\n%s\nerwartet:\n%s", got, want)
	}
	if len(h.aufrufe) != 1 {
		t.Fatalf("StaDa soll nur einmal abgerufen werden, %d Aufrufe", len(h.aufrufe))
	}
}

func TestIRISLaedtBahnhofslisteNachAbstandNeu(t *testing.T) {
	h := &testHoler{antworten: map[string]abruf.Ergebnis{"https://stada.test/stations": {Status: 200, Inhalt: []byte(stadaJSON)}}}
	e := irisEinst()
	e.BahnhofslisteAbstand = einstellungen.Dauer(2 * time.Hour)
	q := NeuIRIS(e, h)
	jetzt := time.Date(2026, 10, 5, 10, 0, 0, 0, time.UTC)
	q.Anfragen(ctx, jetzt)
	q.Anfragen(ctx, jetzt.Add(time.Hour))
	q.Anfragen(ctx, jetzt.Add(2*time.Hour+time.Second))
	if len(h.aufrufe) != 2 {
		t.Fatalf("erwartet 2 StaDa-Abrufe, bekam %d", len(h.aufrufe))
	}
}

func TestIRISFesteListeOhneStada(t *testing.T) {
	h := &testHoler{}
	e := irisEinst()
	e.Bahnhofsliste = []string{"8000105"}
	e.ProTakt = 1
	e.PlanVorlaufStunden = 0
	a, err := NeuIRIS(e, h).Anfragen(ctx, time.Date(2026, 10, 5, 22, 30, 0, 0, time.UTC))
	if err != nil || strings.Join(stroeme(a), ",") != "fchg/8000105,plan/8000105/261006/00" || len(h.aufrufe) != 0 {
		t.Fatalf("%v, %v, Aufrufe %v", stroeme(a), err, h.aufrufe)
	}
}

func TestIRISLeereListeMeldetFehler(t *testing.T) {
	h := &testHoler{antworten: map[string]abruf.Ergebnis{"https://stada.test/stations": {Status: 200, Inhalt: []byte(`{"result":[]}`)}}}
	_, err := NeuIRIS(irisEinst(), h).Anfragen(ctx, time.Now())
	if err == nil || !strings.Contains(err.Error(), "Bahnhofsliste ist leer") {
		t.Fatalf("erwartet Hinweis auf leere Liste, bekam %v", err)
	}
}

func TestBaueKenntArten(t *testing.T) {
	if _, err := Baue("x", einstellungen.Quelle{Art: "ftp"}, &testHoler{}); err == nil || !strings.Contains(err.Error(), "ftp") {
		t.Fatalf("unbekannte Art: %v", err)
	}
}
