package rekonstruktion

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/oepnvnet/server/internal/einstellungen"
)

// Reisezeiten je Abfahrtszeit und Tag: Plan, Wirklichkeit, Raster und Tage aus den Einstellungen (hier andere
// Werte als die Vorgabe); als NDJSON mit Schritten für die Ladeanzeige.
func TestReisezeiten(t *testing.T) {
	p := testPlan(t)
	e := testEinstellungen()
	e.ReiseZeitenRasterMin, e.ReiseZeitenMaxTage, e.ReiseZeitenMinTage, e.ReiseZeitenBlock = 20, 2, 5, einstellungen.Dauer(time.Hour)
	a, _ := NeueAuskunft(e, &testQuelle{p: p}, NeueGeo("http://127.0.0.1:1", "", "test", time.Second), slog.New(slog.NewTextHandler(io.Discard, nil)))
	a.jetzt = func() time.Time { return time.Unix(zeit(p, 12, 0)+86400, 0) }
	if err := a.Aktualisiere(context.Background()); err != nil {
		t.Fatal(err)
	}
	var schritte []string
	z, err := a.Reisezeiten(context.Background(), "halt:A", "halt:D", 7, 9, "alle", func(s ReiseSchritt) { schritte = append(schritte, s.Text) })
	if err != nil {
		t.Fatal(err)
	}
	if len(z.Tage) != 2 || z.Tage[1] != testTag.String() || len(z.Abfahrten) != 6 || z.Abfahrten[0].Ab != "07:00" || z.Abfahrten[3].Ab != "08:00" {
		t.Fatalf("Tage und Raster: %v %+v", z.Tage, z.Abfahrten)
	}
	f := z.Abfahrten[3].Fahrten[1] // 08:00 am Testtag; RE1 ohne Echtzeit, Ausgang deshalb unbekannt
	if f.SollMin == nil || *f.SollMin != 35 || f.IstMin != nil || !f.OhneEchtzeit || f.ZugAb != "08:00" || f.Linie != "RE1" {
		t.Fatalf("08:00 am Testtag: %+v soll %v ist %v", f, deref(f.SollMin), deref(f.IstMin))
	}
	if len(z.Hinweise) != 1 || !strings.Contains(z.Hinweise[0], "2 Tagen") {
		t.Fatalf("Hinweis auf schmale Grundlage: %v", z.Hinweise)
	}
	if len(schritte) == 0 || !strings.Contains(strings.Join(schritte, "\n"), "Verbindungen laut Plan") {
		t.Fatalf("Schritte: %v", schritte)
	}
	// zweiter Aufruf aus dem Zwischenspeicher
	schritte = nil
	if _, err := a.Reisezeiten(context.Background(), "halt:A", "halt:D", 7, 9, "alle", func(s ReiseSchritt) { schritte = append(schritte, s.Text) }); err != nil || !strings.Contains(strings.Join(schritte, "\n"), "Zwischenspeicher") {
		t.Fatalf("Zwischenspeicher: %v %v", err, schritte)
	}
	for _, falsch := range []struct {
		art      string
		von, bis int
		teil     string
	}{{"feiertag", 7, 9, "Tagesart"}, {"alle", 9, 7, "Zeitfenster"}} {
		if _, err := a.Reisezeiten(context.Background(), "halt:A", "halt:D", falsch.von, falsch.bis, falsch.art, nil); err == nil || !strings.Contains(err.Error(), falsch.teil) {
			t.Errorf("%+v: %v", falsch, err)
		}
	}
	w := httptest.NewRecorder()
	a.OeffentlicherHandler().ServeHTTP(w, httptest.NewRequest("GET", "/reise/zeiten?von=halt:A&nach=halt:D&von_h=8&bis_h=9&fortschritt=1", nil))
	if s := w.Body.String(); w.Code != 200 || !strings.Contains(s, `{"schritt":`) || !strings.Contains(s, `{"ergebnis":`) || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/x-ndjson") {
		t.Fatalf("NDJSON: %d %s", w.Code, s)
	}
	w = httptest.NewRecorder()
	a.OeffentlicherHandler().ServeHTTP(w, httptest.NewRequest("GET", "/reise/einzeln?von=halt:A&nach=halt:D&ab=2026-10-06%2008:00", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"realistisch"`) || !strings.Contains(w.Body.String(), `"rueckblickend"`) {
		t.Fatalf("einzelne Reise öffentlich: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	a.OeffentlicherHandler().ServeHTTP(w, httptest.NewRequest("GET", "/reise/zeiten?von=halt:A&nach=halt:D&von_h=acht", nil))
	if w.Code != 400 || !strings.Contains(w.Body.String(), "ganze Stunde") {
		t.Fatalf("falsche Stunde: %d %s", w.Code, w.Body.String())
	}
}

// mitEchtzeitQuelle gibt am Testtag zusätzlich RE1 (eine Minute später in Bahnhof), RB2 und Bus 6 Echtzeit.
type mitEchtzeitQuelle struct{ *testQuelle }

func (q mitEchtzeitQuelle) LadeEchtzeit(ctx context.Context, p *Fahrplan, z *Zeitleiste, e Echtzeitplan) error {
	if err := q.testQuelle.LadeEchtzeit(ctx, p, z, e); err != nil {
		return err
	}
	if z.Datum == testTag && !z.HatEchtzeit(0) {
		bekannt := []uint32{uint32(zeit(p, 7, 0))}
		z.Fuege(p, "rt", 0, []uint32{2}, bekannt, []int64{zeit(p, 8, 11)}, []int64{zeit(p, 8, 11)}, []uint8{0}, []uint8{0})
		z.Fuege(p, "rt", 1, []uint32{2}, bekannt, []int64{zeit(p, 8, 40)}, []int64{zeit(p, 8, 40)}, []uint8{0}, []uint8{0})
		z.Fuege(p, "rt", 5, []uint32{2}, bekannt, []int64{zeit(p, 8, 55)}, []int64{zeit(p, 8, 55)}, []uint8{0}, []uint8{0})
	}
	return nil
}

// Jede Fahrt nennt die Fahrten ihres Plans mit Soll und Ist und den Halt, an dem der Plan riss. Fuhr der Reisende
// mit einem Verkehrsmittel ohne Echtzeit, ist der Ausgang unbekannt statt pünktlich.
func TestReisezeitenAbschnitteUndOhneEchtzeit(t *testing.T) {
	p := testPlan(t)
	e := testEinstellungen()
	e.ReiseZeitenRasterMin, e.ReiseZeitenMaxTage = 60, 2
	a, _ := NeueAuskunft(e, mitEchtzeitQuelle{&testQuelle{p: p}}, NeueGeo("http://127.0.0.1:1", "", "test", time.Second), slog.New(slog.NewTextHandler(io.Discard, nil)))
	a.jetzt = func() time.Time { return time.Unix(zeit(p, 12, 0)+86400, 0) }
	if err := a.Aktualisiere(context.Background()); err != nil {
		t.Fatal(err)
	}
	z, err := a.Reisezeiten(context.Background(), "halt:A", "halt:D", 8, 9, "alle", nil)
	if err != nil {
		t.Fatal(err)
	}
	vortag, tag := z.Abfahrten[0].Fahrten[0], z.Abfahrten[0].Fahrten[1]

	// am Testtag: RE1 eine Minute später, Bus 4 fällt aus, weiter mit Bus 6 (alle mit Echtzeit)
	if len(tag.Abschnitte) != 2 {
		t.Fatalf("Abschnitte am Testtag: %+v", tag.Abschnitte)
	}
	re, bus := tag.Abschnitte[0], tag.Abschnitte[1]
	if re.Linie != "RE1" || re.Von != "Anfang" || re.Nach != "Bahnhof" || re.SollAb != "08:00" || re.SollAn != "08:10" ||
		re.IstAb == nil || *re.IstAb != "08:00" || re.IstAn == nil || *re.IstAn != "08:11" || re.Ausfall {
		t.Errorf("RE1: %+v ist %v %v", re, re.IstAb, re.IstAn)
	}
	if bus.Linie != "Bus 4" || bus.Von != "Ecke" || bus.Nach != "Dorf" || bus.SollAb != "08:16" || bus.SollAn != "08:35" || !bus.Ausfall || bus.IstAn != nil {
		t.Errorf("Bus 4: %+v", bus)
	}
	if !tag.Gerissen || tag.Riss != "Bahnhof" || tag.OhneEchtzeit || tag.IstMin == nil || *tag.IstMin != 55 {
		t.Errorf("Testtag: gerissen %v in %q, ohne Echtzeit %v, ist %v", tag.Gerissen, tag.Riss, tag.OhneEchtzeit, deref(tag.IstMin))
	}

	// am Vortag ohne jede Echtzeit: Plan wie immer, Ausgang unbekannt, nicht pünktlich
	if !vortag.OhneEchtzeit || vortag.IstMin != nil || vortag.Gerissen || vortag.SollMin == nil || len(vortag.Abschnitte) != 2 ||
		vortag.Abschnitte[0].IstAn != nil || vortag.Abschnitte[1].Ausfall {
		t.Errorf("Vortag: %+v ist %v", vortag, deref(vortag.IstMin))
	}
}

func deref(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}
