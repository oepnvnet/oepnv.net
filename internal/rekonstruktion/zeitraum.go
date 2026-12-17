package rekonstruktion

import (
	"context"
	"fmt"
	"github.com/oepnvnet/server/internal/datenbank"
	"sync"
	"time"
)

// Zeitraumquelle kennt den Beginn der Echtzeit-Aufzeichnung (erster Abruf).
type Zeitraumquelle interface {
	Aufzeichnungsbeginn(ctx context.Context, quellen []string) (time.Time, error)
}

var abfrageAufzeichnungsbeginn = datenbank.Benenne("aufzeichnungsbeginn")

// Aufzeichnungsbeginn: erster Abruf. Die Betriebstage davor enthalten nur Fahrten über Mitternacht.
func (q CHQuelle) Aufzeichnungsbeginn(ctx context.Context, quellen []string) (time.Time, error) {
	rows, err := q.CH.Zeilen(ctx, abfrageAufzeichnungsbeginn, `SELECT min(abgerufen) FROM echtzeit_aenderung
WHERE quelle IN ? AND start_datum <= (SELECT min(start_datum) + 1 FROM echtzeit_aenderung WHERE quelle IN ?)`, quellen, quellen)
	if err != nil {
		return time.Time{}, fmt.Errorf("Der Beginn der Echtzeit-Aufzeichnung lässt sich nicht lesen: %w", err)
	}
	defer rows.Close()
	var t time.Time
	if rows.Next() {
		if err := rows.Scan(&t); err != nil {
			return time.Time{}, fmt.Errorf("Der Beginn der Echtzeit-Aufzeichnung ist nicht lesbar: %w", err)
		}
	}
	return t, rows.Err()
}

// zeitraumSpeicher hält den Beginn der Aufzeichnung für auskunft.nachladen.
type zeitraumSpeicher struct {
	mu     sync.Mutex
	erster time.Time
	geholt time.Time
}

// aufzeichnungsbeginn liefert den ersten Abruf mit Echtzeit in der Zeitzone der Auskunft. Ohne
// Zeitraumquelle oder bei einem Fehler gilt der Beginn von heute minus auskunft.tage_im_speicher.
func (a *Auskunft) aufzeichnungsbeginn(ctx context.Context) time.Time {
	jetzt := a.jetzt()
	heute := time.Date(jetzt.In(a.zone).Year(), jetzt.In(a.zone).Month(), jetzt.In(a.zone).Day(), 0, 0, 0, 0, a.zone)
	ersatz := heute.AddDate(0, 0, -(a.e.TageImSpeicher - 1))
	zq, ok := a.q.(Zeitraumquelle)
	if !ok {
		return ersatz
	}
	s := &a.zeitraum
	s.mu.Lock()
	defer s.mu.Unlock()
	// der Beginn ändert sich nur, wenn alte Daten gelöscht werden: einmal am Tag nachsehen reicht (vorher jede Minute,
	// 11.10.2026: 1.336 Abfragen am Tag mit je 257 Mio. gelesenen Zeilen)
	if !s.erster.IsZero() && DatumAus(s.geholt.In(a.zone)) == DatumAus(jetzt.In(a.zone)) {
		return s.erster
	}
	t, err := zq.Aufzeichnungsbeginn(ctx, a.e.EchtzeitVorrang)
	if err != nil || t.IsZero() || t.Year() < 2000 {
		if err != nil {
			a.log.Warn("Beginn der Aufzeichnung unbekannt; die Karte bietet die Tage im Speicher an", "fehler", err)
		}
		return ersatz
	}
	s.erster = t.In(a.zone)
	s.geholt = jetzt
	return s.erster
}
