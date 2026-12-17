package umwelt

import (
	"context"
	"testing"
	"time"
)

// festeFeiertage kennt den 3. Oktober (überall), Allerheiligen (BW, BY, NW, RP, SL) und Weihnachten (überall).
type festeFeiertage struct{}

func (festeFeiertage) Tag(_ context.Context, land string, t time.Time) (string, string, string, error) {
	switch {
	case t.Month() == 10 && t.Day() == 3:
		return "", "Tag der Deutschen Einheit", "", nil
	case t.Month() == 11 && t.Day() == 1 && (land == "DE-BW" || land == "DE-BY" || land == "DE-NW" || land == "DE-RP" || land == "DE-SL"):
		return "", "Allerheiligen", "", nil
	case t.Month() == 12 && (t.Day() == 25 || t.Day() == 26), t.Month() == 1 && t.Day() == 1:
		return "", "Weihnachten", "", nil
	case land == "DE-BY" && t.Month() == 10 && t.Day() >= 26 && t.Day() <= 30:
		return "", "", "Herbstferien", nil
	}
	return "", "", "", nil
}

func TestKalender(t *testing.T) {
	z, err := Kalender(context.Background(), festeFeiertage{}, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), time.Date(2027, 3, 31, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	finde := func(merkmal, land string) []string {
		var tage []string
		for _, x := range z {
			if x.Merkmal == merkmal && x.Land == land {
				tage = append(tage, x.Tag.Format("01-02")+" "+x.Text)
			}
		}
		return tage
	}
	pruefe := func(merkmal, land string, erwartet ...string) {
		t.Helper()
		if g := finde(merkmal, land); len(g) != len(erwartet) || (len(g) > 0 && g[0][:5] != erwartet[0]) || (len(g) > 1 && g[len(g)-1][:5] != erwartet[len(erwartet)-1]) {
			t.Errorf("%s %s: %v, erwartet %v", merkmal, land, g, erwartet)
		}
	}
	pruefe("zeitumstellung", "00", "10-25", "03-28")
	pruefe("fahrplanwechsel", "00", "12-13")
	// 30.10.2026 ist ein Freitag; 31.12. und 24.12. sind bankfrei, also Mittwoch, 30.12.
	pruefe("zahltag", "00", "10-30", "11-30", "12-30", "01-29", "02-26", "03-31")
	pruefe("black_friday", "00", "11-27")
	pruefe("adventssamstag", "00", "12-05", "12-12", "12-19")
	pruefe("karneval", "00", "02-04", "02-08", "02-09", "02-10")
	// Freitag, 2.10.2026, vor dem Samstag, 3.10.: kein Brückentag; Montag, 2.11. nach Allerheiligen (Sonntag): keiner;
	// Donnerstag, 24.12.: nein (kein Feiertag davor), Montag, 28.12.: nein
	pruefe("brueckentag", "09")
	pruefe("feiertag", "09", "10-03", "11-01", "12-25", "12-26", "01-01")
	pruefe("schulferien", "09", "10-26", "10-27", "10-28", "10-29", "10-30")
	if o := Ostersonntag(2027); !o.Equal(time.Date(2027, 3, 28, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("Ostern 2027: %s", o)
	}
}

func TestBrueckentag(t *testing.T) {
	// Allerheiligen 2029 ist ein Donnerstag: Freitag, 2.11.2029, ist in Bayern ein Brückentag, in Berlin nicht
	z, err := Kalender(context.Background(), festeFeiertage{}, time.Date(2029, 10, 30, 0, 0, 0, 0, time.UTC), time.Date(2029, 11, 5, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	var by, be int
	for _, x := range z {
		if x.Merkmal == "brueckentag" {
			if x.Land == "09" && x.Tag.Day() == 2 {
				by++
			}
			if x.Land == "11" {
				be++
			}
		}
	}
	if by != 1 || be != 0 {
		t.Fatalf("Brückentage Bayern %d, Berlin %d", by, be)
	}
}

func TestSonneKassel(t *testing.T) {
	// Vergleich mit den Formeln des NOAA Solar Calculator (unabhängig gerechnet): Kassel am 17.12.2026 Aufgang 08:22,
	// Untergang 16:14, am 21.06.2026 05:06 und 21:42 Ortszeit; erlaubt sind zwei Minuten
	berlin, _ := time.LoadLocation("Europe/Berlin")
	for _, f := range []struct {
		tag        time.Time
		auf, unter string
	}{
		{time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC), "08:22", "16:14"},
		{time.Date(2026, 6, 21, 0, 0, 0, 0, time.UTC), "05:06", "21:42"},
	} {
		auf, unter, d, ok := Sonne(f.tag, 51.3127, 9.4797)
		if !ok || !d.After(unter) {
			t.Fatalf("%s: keine Sonne oder Dämmerung vor dem Untergang", f.tag)
		}
		for _, p := range []struct {
			ist  time.Time
			soll string
		}{{auf, f.auf}, {unter, f.unter}} {
			soll, _ := time.ParseInLocation("2006-01-02 15:04", f.tag.Format("2006-01-02 ")+p.soll, berlin)
			if diff := p.ist.Sub(soll); diff < -2*time.Minute || diff > 2*time.Minute {
				t.Errorf("%s: %s statt %s", f.tag.Format(time.DateOnly), p.ist.In(berlin).Format("15:04"), p.soll)
			}
		}
	}
}
