package abfrage

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"

	"github.com/oepnvnet/server/internal/einstellungen"
	"github.com/oepnvnet/server/internal/frische"
)

// „Heute“ als die letzten Stunden: mit stunden gelten von/bis nicht, die Abfrage nimmt Tag und Stunde ab dem Beginn der
// Stunde stunden-1 Stunden vor der laufenden (Ortszeit) bis jetzt, aus einer Tabelle mit der Spalte stunde.
func TestLetzteStunden(t *testing.T) {
	e := einstellungen.Vorgaben().Editor
	v, _ := LadeVerzeichnis(e, vorgabeGattungen)
	l := &sqlLeser{}
	d := NeuerDienst(v, l, e)
	zone := mustZone(e.Zeitzone)
	d.jetzt = func() time.Time { return time.Date(2026, 12, 17, 8, 30, 0, 0, zone) }
	var csv bytes.Buffer
	if err := d.Pivot(context.Background(), Kartenfrage{Von: "2026-01-01", Bis: "2026-01-02", Stunden: 24, Dimensionen: []string{"tag", "stunde"}}, &csv); err != nil {
		t.Fatal(err)
	}
	if len(l.sqls) == 0 {
		t.Fatal("keine Abfrage")
	}
	sql, par := l.sqls[len(l.sqls)-1], fmt.Sprint(l.par[len(l.par)-1])
	if !strings.Contains(sql, "(tag, stunde) >= (toDate(@ab_tag), toUInt8(@ab_stunde))") || strings.Contains(sql, "ankunft_bahnhof") {
		t.Fatalf("Bedingung auf Tag und Stunde aus einer Tabelle mit Stunde erwartet:\n%s", sql)
	}
	for _, w := range []any{clickhouse.Named("ab_tag", "2026-12-16"), clickhouse.Named("ab_stunde", 9), clickhouse.Named("bis_tag", "2026-12-17"),
		clickhouse.Named("bis_stunde", 8), clickhouse.Named("von", "2026-12-16"), clickhouse.Named("bis", "2026-12-17")} {
		if !strings.Contains(par, fmt.Sprint(w)) {
			t.Fatalf("Parameter %v fehlt: %s", w, par)
		}
	}
	for _, falsch := range []int{-1, 49} {
		if err := d.Pivot(context.Background(), Kartenfrage{Stunden: falsch, Dimensionen: []string{"stunde"}}, &csv); err == nil {
			t.Fatalf("stunden = %d angenommen", falsch)
		}
	}
	// Verlauf in Stunden („JJJJ-MM-TT HH“), auch über zwei Tage
	l.sqls = nil
	if _, err := d.Erkunde(context.Background(), Erkundung{Kennzahl: "puenktlichkeit", Stunden: 24, Verlauf: true}); err != nil {
		t.Fatal(err)
	}
	gefunden := false
	for _, s := range l.sqls {
		gefunden = gefunden || strings.Contains(s, "leftPad(toString(stunde), 2, '0')")
	}
	if !gefunden {
		t.Fatalf("Verlauf je Stunde erwartet: %v", l.sqls)
	}
}

// Das Verzeichnis nennt stunden_max; erst dann schickt die Oberfläche stunden.
func TestVerzeichnisNenntStundenMax(t *testing.T) {
	e := einstellungen.Vorgaben().Editor
	v, _ := LadeVerzeichnis(e, vorgabeGattungen)
	d := NeuerDienst(v, &sqlLeser{}, e)
	mux := frische.NeuerMux(frische.Lebensdauern{})
	d.Routen(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/erkunden/verzeichnis", nil))
	var m map[string]any
	json.Unmarshal(w.Body.Bytes(), &m)
	if m["stunden_max"] != float64(48) {
		t.Fatalf("stunden_max: %v", m["stunden_max"])
	}
}
