package abfrage

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/oepnvnet/server/internal/einstellungen"
)

// Richtungen mit genug Fahrten (editor.linienverlauf_min_fahrten, hier 4 statt der Vorgabe), Halte nach ihrer
// Position in der Fahrt; der Linienname geht als Parameter in die Abfrage.
func TestLinienverlauf(t *testing.T) {
	e := einstellungen.Vorgaben().Editor
	e.LinienverlaufMinFahrten, e.LinienverlaufRichtungen = 4, 1
	p := func(v float64) *float64 { return &v }
	d, l := anlagenDienst(t, e, regel{"OVER (PARTITION BY tag, fahrt)", [][]any{
		{"Göttingen", "Kassel Hbf", -20.0, uint64(10), uint64(9), p(2.0), p(90.0), uint64(0), uint64(10)},
		{"Göttingen", "Hann. Münden", -40.0, uint64(10), uint64(9), p(1.0), p(95.0), uint64(0), uint64(10)},
		{"Göttingen", "Göttingen", 0.0, uint64(10), uint64(9), p(4.5), p(70.0), uint64(1), uint64(10)},
		{"Kassel Hbf", "Göttingen", 0.0, uint64(3), uint64(3), p(0.0), p(100.0), uint64(0), uint64(3)},
	}})
	v, err := d.Linienverlauf(context.Background(), Musterfrage{Von: "2026-10-09", Linie: "RE9 · cantus"})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Richtungen) != 1 || v.Richtungen[0].Ziel != "Göttingen" || v.Richtungen[0].Fahrten != 10 {
		t.Fatalf("Richtungen: %+v", v.Richtungen)
	}
	h := v.Richtungen[0].Halte
	if len(h) != 3 || h[0].Bahnhof != "Hann. Münden" || h[2].Bahnhof != "Göttingen" || *h[2].Mittel != 4.5 {
		t.Fatalf("Halte: %+v", h)
	}
	if strings.Contains(l.sqls[len(l.sqls)-1], "RE9") || !strings.Contains(fmt.Sprint(l.par), "RE9 · cantus") {
		t.Fatal("Linie gehört in die Parameter")
	}
	if _, err := d.Linienverlauf(context.Background(), Musterfrage{Von: "2026-10-09"}); err == nil || !strings.Contains(err.Error(), "Linie fehlt") {
		t.Fatalf("ohne Linie: %v", err)
	}
}
