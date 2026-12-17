package umwelt

import (
	"context"
	"fmt"
	"time"
)

// Feiertage liefert Name des Feiertags und der Schulferien eines Landes (ISO 3166-2, etwa DE-BY) an einem Tag
// (kalender.Kalender aus der OpenHolidays API).
type Feiertage interface {
	Tag(ctx context.Context, land string, tag time.Time) (art, feiertag, ferien string, err error)
}

// KalenderZeile ist ein Merkmal eines Tages in einem Land ('00': ganz Deutschland).
type KalenderZeile struct {
	Tag     time.Time
	Land    string
	Merkmal string
	Wert    float32
	Text    string
}

// Laender nennt die Länderschlüssel des AGS in Reihenfolge.
var Laender = []string{"01", "02", "03", "04", "05", "06", "07", "08", "09", "10", "11", "12", "13", "14", "15", "16"}

// isoLand übersetzt den Länderschlüssel in den Code von OpenHolidays.
var isoLand = map[string]string{"01": "DE-SH", "02": "DE-HH", "03": "DE-NI", "04": "DE-HB", "05": "DE-NW", "06": "DE-HE", "07": "DE-RP",
	"08": "DE-BW", "09": "DE-BY", "10": "DE-SL", "11": "DE-BE", "12": "DE-BB", "13": "DE-MV", "14": "DE-SN", "15": "DE-ST", "16": "DE-TH"}

// Ostersonntag nach der Gaußschen Osterformel (gregorianisch, Algorithmus von Meeus/Jones/Butcher).
func Ostersonntag(jahr int) time.Time {
	a, b, c := jahr%19, jahr/100, jahr%100
	d, e := b/4, b%4
	f := (b + 8) / 25
	g := (b - f + 1) / 3
	h := (19*a + b - d - g + 15) % 30
	i, k := c/4, c%4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	monat := (h + l - 7*m + 114) / 31
	tag := (h+l-7*m+114)%31 + 1
	return time.Date(jahr, time.Month(monat), tag, 0, 0, 0, 0, time.UTC)
}

// letzterWochentag liefert den letzten Wochentag w eines Monats.
func letzterWochentag(jahr int, monat time.Month, w time.Weekday) time.Time {
	t := time.Date(jahr, monat+1, 0, 0, 0, 0, 0, time.UTC)
	for t.Weekday() != w {
		t = t.AddDate(0, 0, -1)
	}
	return t
}

// ersterAdvent ist der vierte Sonntag vor dem 25. Dezember.
func ersterAdvent(jahr int) time.Time {
	t := time.Date(jahr, 12, 24, 0, 0, 0, 0, time.UTC)
	for t.Weekday() != time.Sunday {
		t = t.AddDate(0, 0, -1)
	}
	return t.AddDate(0, 0, -21)
}

func gleich(a, b time.Time) bool { return a.Year() == b.Year() && a.YearDay() == b.YearDay() }

// Kalender rechnet die Merkmale der Tage von bis bis (beide eingeschlossen). Bundesweit ('00'): zeitumstellung
// (+1 im Frühjahr, -1 im Herbst), fahrplanwechsel, zahltag (letzter Bankarbeitstag des Monats: Gehälter und Renten),
// black_friday, adventszeit, adventssamstag, karneval (Weiberfastnacht bis Aschermittwoch); je Land: feiertag und
// schulferien (Text: Name) aus f und brueckentag (Werktag zwischen Feiertag und Wochenende oder zwei Feiertagen).
func Kalender(ctx context.Context, f Feiertage, von, bis time.Time) ([]KalenderZeile, error) {
	var z []KalenderZeile
	feiertag := map[string]map[time.Time]string{}
	for _, l := range Laender {
		feiertag[l] = map[time.Time]string{}
	}
	// Feiertage einen Tag vor und nach dem Zeitraum für Brückentage und Zahltage am Rand
	for t := von.AddDate(0, 0, -7); !t.After(bis.AddDate(0, 0, 7)); t = t.AddDate(0, 0, 1) {
		for _, l := range Laender {
			_, ft, ferien, err := f.Tag(ctx, isoLand[l], t)
			if err != nil {
				return nil, fmt.Errorf("Feiertage %s %s: %w", l, t.Format(time.DateOnly), err)
			}
			if ft != "" {
				feiertag[l][t] = ft
			}
			if !t.Before(von) && !t.After(bis) {
				if ft != "" {
					z = append(z, KalenderZeile{t, l, "feiertag", 1, ft})
				}
				if ferien != "" {
					z = append(z, KalenderZeile{t, l, "schulferien", 1, ferien})
				}
			}
		}
	}
	frei := func(l string, t time.Time) bool {
		_, ft := feiertag[l][t]
		return ft || t.Weekday() == time.Saturday || t.Weekday() == time.Sunday
	}
	// bundesweit: Feiertag in allen Ländern
	bundesFeiertag := func(t time.Time) bool {
		for _, l := range Laender {
			if _, ok := feiertag[l][t]; !ok {
				return false
			}
		}
		return true
	}
	bankfrei := func(t time.Time) bool {
		return t.Weekday() == time.Saturday || t.Weekday() == time.Sunday || bundesFeiertag(t) ||
			(t.Month() == 12 && (t.Day() == 24 || t.Day() == 31))
	}
	for t := von; !t.After(bis); t = t.AddDate(0, 0, 1) {
		j := t.Year()
		bund := func(m string, w float32, text string) { z = append(z, KalenderZeile{t, "00", m, w, text}) }
		if gleich(t, letzterWochentag(j, time.March, time.Sunday)) {
			bund("zeitumstellung", 1, "Sommerzeit beginnt")
		}
		if gleich(t, letzterWochentag(j, time.October, time.Sunday)) {
			bund("zeitumstellung", -1, "Sommerzeit endet")
		}
		// Fahrplanwechsel in Europa: in der Nacht vom zweiten Samstag im Dezember auf den Sonntag
		if t.Month() == 12 && t.Weekday() == time.Sunday && t.Day() >= 9 && t.Day() <= 15 {
			bund("fahrplanwechsel", 1, "Fahrplanwechsel")
		}
		// letzter Bankarbeitstag des Monats
		ende := time.Date(j, t.Month()+1, 0, 0, 0, 0, 0, time.UTC)
		for bankfrei(ende) {
			ende = ende.AddDate(0, 0, -1)
		}
		if gleich(t, ende) {
			bund("zahltag", 1, "letzter Bankarbeitstag: Gehälter und Renten")
		}
		// Black Friday: Tag nach dem vierten Donnerstag im November
		if t.Month() == 11 && t.Weekday() == time.Friday && t.Day() >= 23 && t.Day() <= 29 {
			bund("black_friday", 1, "Black Friday")
		}
		advent := ersterAdvent(j)
		if !t.Before(advent) && t.Month() == 12 && t.Day() <= 24 || gleich(t, advent) {
			bund("adventszeit", 1, "Adventszeit")
			if t.Weekday() == time.Saturday {
				bund("adventssamstag", 1, "Adventssamstag")
			}
		}
		ostern := Ostersonntag(j)
		for d, name := range map[int]string{-52: "Weiberfastnacht", -48: "Rosenmontag", -47: "Fastnachtsdienstag", -46: "Aschermittwoch"} {
			if gleich(t, ostern.AddDate(0, 0, d)) {
				bund("karneval", 1, name)
			}
		}
		for _, l := range Laender {
			if frei(l, t) {
				continue
			}
			vor, nach := t.AddDate(0, 0, -1), t.AddDate(0, 0, 1)
			_, ftVor := feiertag[l][vor]
			_, ftNach := feiertag[l][nach]
			if (ftVor && frei(l, nach)) || (ftNach && frei(l, vor)) {
				z = append(z, KalenderZeile{t, l, "brueckentag", 1, "Brückentag"})
			}
		}
	}
	return z, nil
}
