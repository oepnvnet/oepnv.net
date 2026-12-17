package abfrage

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/oepnvnet/server/internal/einstellungen"
)

// Wetter zum Zeitpunkt: je Gemeinde die ernsteste Warnung im Fenster editor.wetter_fenster, Schweren aus
// editor.wetter_schwere; ein zweiter Aufruf kommt aus dem Zwischenspeicher.
func TestWetterZumZeitpunkt(t *testing.T) {
	e := einstellungen.Vorgaben().Editor
	e.WetterFenster = einstellungen.Dauer(2 * time.Hour) // anderer Wert als die Vorgabe
	e.WetterSchwere = []string{"Moderate", "Severe"}     // ohne Minor und Extreme
	d, l := anlagenDienst(t, e, regel{"indexOf(@schwere, wetter)", [][]any{{"Kassel", 51.31, 9.48, "Moderate", "NEBEL", uint64(2169)}}})
	orte, err := d.WetterZu(context.Background(), Wetterfrage{Zeit: "2026-10-07T06:15:40Z"})
	if err != nil {
		t.Fatal(err)
	}
	if len(orte) != 1 || orte[0].Gemeinde != "Kassel" || orte[0].Schwere != "Moderate" || orte[0].Ereignis != "NEBEL" || orte[0].Halte != 2169 {
		t.Fatalf("Orte: %+v", orte)
	}
	par := map[string]any{}
	for _, p := range l.par[0] {
		if n, ok := p.(driver.NamedValue); ok {
			par[n.Name] = n.Value
		}
	}
	if par["von"] != "2026-10-07 05:15:00" || par["bis"] != "2026-10-07 07:15:00" || par["tag_von"] != "2026-10-06" || par["tag_bis"] != "2026-10-08" ||
		fmt.Sprint(par["schwere"]) != "[Moderate Severe]" {
		t.Fatalf("Parameter: %v", par)
	}
	wetterAbfragen := func() (n int) {
		for _, s := range l.sqls {
			if strings.Contains(s, "indexOf(@schwere, wetter)") {
				n++
			}
		}
		return n
	}
	if _, err := d.WetterZu(context.Background(), Wetterfrage{Zeit: "2026-10-07T06:15:00Z"}); err != nil || wetterAbfragen() != 1 {
		t.Fatalf("zweiter Aufruf derselben Minute soll aus dem Zwischenspeicher kommen: %v, %d Abfragen", err, wetterAbfragen())
	}
	if _, err := d.WetterZu(context.Background(), Wetterfrage{Zeit: "morgen früh"}); err == nil || !strings.Contains(err.Error(), "Zeitpunkt") {
		t.Fatalf("Eingabefehler erwartet: %v", err)
	}
}
