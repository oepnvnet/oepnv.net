package rekonstruktion

import (
	"context"
	"io"
	"log/slog"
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
