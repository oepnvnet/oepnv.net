package werkzeuge

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/oepnvnet/server/internal/datenbank"
)

type testAbfrager struct{ sql []string }

func (a *testAbfrager) AlsText(_ context.Context, _ *datenbank.Abfrage, sql string) ([][]string, error) {
	a.sql = append(a.sql, sql)
	switch {
	case strings.Contains(sql, "system.parts"):
		return [][]string{{"Tabelle", "Zeilen"}, {"echtzeit_aenderung", "123"}}, nil
	case strings.Contains(sql, "messluecke"):
		return nil, errors.New("Sicht fehlt")
	}
	return [][]string{{"Tag"}}, nil
}

func TestMessbericht(t *testing.T) {
	var b bytes.Buffer
	a := &testAbfrager{}
	tag := time.Date(2026, 10, 6, 0, 0, 0, 0, time.UTC)
	if err := Messbericht(context.Background(), &b, a, tag, tag.AddDate(0, 0, 6)); err != nil {
		t.Fatal(err)
	}
	s := b.String()
	for _, teil := range []string{"# Messbericht 2026-10-06 bis 2026-10-12", "| echtzeit_aenderung | 123 |", "|---|---|", "Abfrage fehlgeschlagen: Sicht fehlt", "keine Daten"} {
		if !strings.Contains(s, teil) {
			t.Errorf("Bericht enthält %q nicht:\n%s", teil, s)
		}
	}
	if !strings.Contains(strings.Join(a.sql, "\n"), "BETWEEN '2026-10-06' AND '2026-10-12'") {
		t.Fatal("Zeitraum fehlt in den Abfragen")
	}
}
