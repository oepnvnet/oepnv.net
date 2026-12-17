package umwelt

import (
	"math"
	"time"
)

// Sonne liefert Aufgang und Untergang (Sonnenmitte 0,833° unter dem Horizont) und das Ende der bürgerlichen
// Dämmerung (6° unter dem Horizont) an einem Tag und Ort, nach der Sonnenaufgangsgleichung (Genauigkeit rund eine
// Minute). ok=false bei Polartag oder Polarnacht.
func Sonne(tag time.Time, lat, lon float64) (auf, unter, daemmerung time.Time, ok bool) {
	tag = time.Date(tag.Year(), tag.Month(), tag.Day(), 12, 0, 0, 0, time.UTC)
	jd := float64(tag.Unix())/86400 + 2440587.5
	n := math.Round(jd - 2451545.0 + 0.0008)
	js := n - lon/360
	m := math.Mod(357.5291+0.98560028*js, 360)
	mr := m * math.Pi / 180
	c := 1.9148*math.Sin(mr) + 0.02*math.Sin(2*mr) + 0.0003*math.Sin(3*mr)
	l := math.Mod(m+c+180+102.9372, 360) * math.Pi / 180
	transit := 2451545.0 + js + 0.0053*math.Sin(mr) - 0.0069*math.Sin(2*l)
	dek := math.Asin(math.Sin(l) * math.Sin(23.4397*math.Pi/180))
	phi := lat * math.Pi / 180
	winkel := func(h float64) (float64, bool) {
		x := (math.Sin(h*math.Pi/180) - math.Sin(phi)*math.Sin(dek)) / (math.Cos(phi) * math.Cos(dek))
		if x < -1 || x > 1 {
			return 0, false
		}
		return math.Acos(x) * 180 / math.Pi, true
	}
	zeit := func(j float64) time.Time {
		return time.Unix(int64(math.Round((j-2440587.5)*86400)), 0).UTC()
	}
	w0, ok1 := winkel(-0.833)
	w6, ok2 := winkel(-6)
	if !ok1 || !ok2 {
		return time.Time{}, time.Time{}, time.Time{}, false
	}
	return zeit(transit - w0/360), zeit(transit + w0/360), zeit(transit + w6/360), true
}
