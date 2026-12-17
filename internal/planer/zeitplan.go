package planer

import (
	"slices"
	"time"

	"github.com/oepnvnet/server/internal/einstellungen"
)

// NaechsterTakt liefert den ersten Zeitpunkt nach jetzt, der zum Zeitplan der Quelle passt (uhrzeiten in UTC, auf
// Wunsch nur an wochentage und in monate). ok=false: die Quelle hat keinen Zeitplan und folgt ihrem Intervall.
func NaechsterTakt(q einstellungen.Quelle, jetzt time.Time) (t time.Time, ok bool) {
	if len(q.Uhrzeiten) == 0 {
		return time.Time{}, false
	}
	jetzt = jetzt.UTC()
	tag := time.Date(jetzt.Year(), jetzt.Month(), jetzt.Day(), 0, 0, 0, 0, time.UTC)
	// höchstens ein Jahr und einen Tag voraus: jeder Monat und jeder Wochentag kommt darin vor
	for i := 0; i <= 367; i++ {
		d := tag.AddDate(0, 0, i)
		if !passtTag(q, d) {
			continue
		}
		var bester time.Time
		for _, u := range q.Uhrzeiten {
			h, err := time.Parse("15:04", u)
			if err != nil {
				continue
			}
			k := d.Add(time.Duration(h.Hour())*time.Hour + time.Duration(h.Minute())*time.Minute)
			if k.After(jetzt) && (bester.IsZero() || k.Before(bester)) {
				bester = k
			}
		}
		if !bester.IsZero() {
			return bester, true
		}
	}
	return time.Time{}, false
}

func passtTag(q einstellungen.Quelle, d time.Time) bool {
	if len(q.Monate) > 0 && !slices.Contains(q.Monate, int(d.Month())) {
		return false
	}
	if len(q.Wochentage) > 0 {
		// time.Weekday zählt ab Sonntag, die Einstellung ab Montag
		kurz := einstellungen.Wochentage[(int(d.Weekday())+6)%7]
		if !slices.Contains(q.Wochentage, kurz) {
			return false
		}
	}
	return true
}

// LaengsteLuecke liefert den größten Abstand zweier Takte im Zeitplan des nächsten Jahres, für die Frist der
// Statusseite; ohne Zeitplan das Intervall.
func LaengsteLuecke(q einstellungen.Quelle, jetzt time.Time) time.Duration {
	t, ok := NaechsterTakt(q, jetzt)
	if !ok {
		return q.Intervall.D()
	}
	var luecke time.Duration
	ende := jetzt.AddDate(1, 0, 0)
	for t.Before(ende) {
		n, ok := NaechsterTakt(q, t)
		if !ok {
			break
		}
		luecke = max(luecke, n.Sub(t))
		t = n
	}
	return luecke
}
