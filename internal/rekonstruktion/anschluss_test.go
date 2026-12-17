package rekonstruktion

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/oepnvnet/server/internal/einstellungen"
)

// Am Bahnhof B kommt RE1 (F1) um 8:10 an; ab fahren S3 (F3) um 8:11 und RB2 (F2) um 8:15. Mit 4 Minuten Umstieg
// ist nur RE1 → RB2 ein Anschluss, ohne Mindestzeit (anderer Wert als die Vorgabe) auch RE1 → S3.
func TestAnschluesse(t *testing.T) {
	p := testPlan(t)
	neu := func(umstieg time.Duration) *Auskunft {
		e := testEinstellungen()
		e.AnschlussUmstieg = einstellungen.Dauer(umstieg)
		a, _ := NeueAuskunft(e, &testQuelle{p: p}, NeueGeo("http://127.0.0.1:1", "", "test", time.Second), slog.New(slog.NewTextHandler(io.Discard, nil)))
		a.jetzt = func() time.Time { return time.Unix(zeit(p, 12, 0), 0) }
		if err := a.Aktualisiere(context.Background()); err != nil {
			t.Fatal(err)
		}
		return a
	}
	z, err := neu(4*time.Minute).Anschluesse(context.Background(), "Bahnhof", testTag.String(), testTag.String())
	if err != nil {
		t.Fatal(err)
	}
	if z.Geplant != 1 || len(z.Haeufig) != 1 || z.Haeufig[0].Von != "RE1" || z.Haeufig[0].Nach != "RB2" || z.Haeufig[0].Herkunft != "Anfang" || z.Haeufig[0].Ziel != "Dorf" || z.UmstiegMin != 4 {
		t.Fatalf("4 min: %+v", z)
	}
	z, err = neu(0).Anschluesse(context.Background(), "Bahnhof", testTag.String(), testTag.String())
	if err != nil || z.Geplant != 2 {
		t.Fatalf("ohne Mindestzeit: %v %+v", err, z)
	}
	if _, err := neu(0).Anschluesse(context.Background(), "Bahnhof", "gestern", "heute"); err == nil || !strings.Contains(err.Error(), "Zeitraum") {
		t.Fatalf("falscher Zeitraum: %v", err)
	}
}

// Paare mit gleichem Sortierwert stehen in fester Reihenfolge, egal in welcher Folge sie aus der Map kommen (#27).
func TestAnschluesseFesteReihenfolge(t *testing.T) {
	paare := []Anschluss{
		{Von: "RE1", Herkunft: "A", Nach: "S1", Ziel: "X", Geplant: 4, Gehalten: 2},
		{Von: "RE1", Herkunft: "B", Nach: "S1", Ziel: "X", Geplant: 4, Gehalten: 2},
		{Von: "RE", Herkunft: "A", Nach: "1S1", Ziel: "X", Geplant: 4, Gehalten: 2}, // Von+Nach wie oben
		{Von: "RE1", Herkunft: "A", Nach: "S1", Ziel: "Y", Geplant: 4, Gehalten: 2},
		{Von: "RB2", Herkunft: "C", Nach: "S2", Ziel: "Z", Geplant: 8, Gehalten: 8},
	}
	var erst string
	for i := range 50 {
		liste := slices.Clone(paare)
		rand.New(rand.NewPCG(uint64(i), 1)).Shuffle(len(liste), func(a, b int) { liste[a], liste[b] = liste[b], liste[a] })
		h, w := ordneAnschluesse(liste, 10, 3)
		s := fmt.Sprint(h, w)
		if erst == "" {
			erst = s
			if len(w) != 4 || w[0].Von != "RE" || w[1].Herkunft != "A" || w[1].Ziel != "X" || w[3].Herkunft != "B" || h[0].Von != "RB2" {
				t.Fatalf("Reihenfolge: häufig %v, wacklig %v", h, w)
			}
		} else if s != erst {
			t.Fatalf("Mischung %d ergibt eine andere Reihenfolge:\n%s\n%s", i, erst, s)
		}
	}
}
