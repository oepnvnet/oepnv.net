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
	f := z.Abfahrten[3].Fahrten[1] // 08:00 am Testtag
	if f.SollMin == nil || *f.SollMin != 35 || f.IstMin == nil || *f.IstMin < 35 || f.ZugAb == "" || f.Linie == "" {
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

func deref(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}
