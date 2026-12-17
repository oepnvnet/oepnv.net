package umwelt

import "math"

// Punkt ist ein Ort mit Kennung.
type Punkt struct {
	Kennung  string
	Lat, Lon float64
}

// Abstand liefert die Entfernung zweier Orte in Metern (Großkreis, Kugel mit 6.371 km).
func Abstand(lat1, lon1, lat2, lon2 float64) float64 {
	const r = 6371000
	p1, p2 := lat1*math.Pi/180, lat2*math.Pi/180
	dp, dl := p2-p1, (lon2-lon1)*math.Pi/180
	a := math.Sin(dp/2)*math.Sin(dp/2) + math.Cos(p1)*math.Cos(p2)*math.Sin(dl/2)*math.Sin(dl/2)
	return 2 * r * math.Asin(math.Sqrt(a))
}

// Naechster liefert je Mitte den nächsten Ort höchstens umkreis Meter entfernt (Kennung der Mitte → Ort, Abstand).
func Naechster(mitten, orte []Punkt, umkreis float64) map[string]struct {
	Ort     string
	Abstand float64
} {
	aus := map[string]struct {
		Ort     string
		Abstand float64
	}{}
	for _, m := range mitten {
		best, bestD := "", math.Inf(1)
		for _, o := range orte {
			// schnelle Vorauswahl über Breite: ein Grad sind rund 111 km
			if math.Abs(o.Lat-m.Lat)*111000 > math.Min(bestD, umkreis) {
				continue
			}
			if d := Abstand(m.Lat, m.Lon, o.Lat, o.Lon); d < bestD {
				best, bestD = o.Kennung, d
			}
		}
		if best != "" && bestD <= umkreis {
			aus[m.Kennung] = struct {
				Ort     string
				Abstand float64
			}{best, bestD}
		}
	}
	return aus
}
