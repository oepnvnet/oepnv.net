// Package umwelt rechnet die Umweltdaten, die nicht aus dem Rohspeicher kommen (Kalender, Tageslicht, Tabellen von
// Hand, Zuordnung der Messorte), und kennt das Raster des DWD-Radars. Die Tabellen umwelt_* und je Form eine Abfrage,
// die sie mit den Fakten verbindet, beschreibt docs/betrieb.md „Umweltdaten“.
package umwelt

import "math"

// Das RADOLAN-Raster des DWD: polarstereographisch, Kugel mit 6370,04 km, wahr in 60° N, Mittelmeridian 10° O,
// 900 x 900 Zellen zu 1 km, die Ecke unten links bei x = -523,4622 km, y = -4658,6447 km. Die Daten beginnen mit der
// südlichsten Zeile, jede Zeile von West nach Ost. Eine Zelle heißt nach ihrer Stelle in den Daten: zeile * 900 + spalte.
const (
	RadolanBreite = 900
	RadolanHoehe  = 900
	radolanR      = 6370.04
	radolanX0     = -523.4622
	radolanY0     = -4658.6447
)

// RadolanXY rechnet geographische Koordinaten (Grad) in Kilometer des RADOLAN-Rasters.
func RadolanXY(lat, lon float64) (x, y float64) {
	phi := lat * math.Pi / 180
	lam := (lon - 10) * math.Pi / 180
	m := (1 + math.Sin(60*math.Pi/180)) / (1 + math.Sin(phi))
	return radolanR * m * math.Cos(phi) * math.Sin(lam), -radolanR * m * math.Cos(phi) * math.Cos(lam)
}

// RadolanZelle liefert die Zelle eines Orts; ok=false außerhalb des Rasters.
func RadolanZelle(lat, lon float64) (zelle int, ok bool) {
	x, y := RadolanXY(lat, lon)
	s, z := int(math.Floor(x-radolanX0)), int(math.Floor(y-radolanY0))
	if s < 0 || s >= RadolanBreite || z < 0 || z >= RadolanHoehe {
		return 0, false
	}
	return z*RadolanBreite + s, true
}

// LandKuerzel ordnet die Namen und Kürzel der Länder dem Länderschlüssel des AGS zu.
var LandKuerzel = map[string]string{
	"Schleswig-Holstein": "01", "Hamburg": "02", "Niedersachsen": "03", "Bremen": "04", "Nordrhein-Westfalen": "05",
	"Hessen": "06", "Rheinland-Pfalz": "07", "Baden-Württemberg": "08", "Bayern": "09", "Saarland": "10", "Berlin": "11",
	"Brandenburg": "12", "Mecklenburg-Vorpommern": "13", "Sachsen": "14", "Sachsen-Anhalt": "15", "Thüringen": "16",
	"SH": "01", "HH": "02", "NI": "03", "HB": "04", "NW": "05", "HE": "06", "RP": "07", "BW": "08", "BY": "09", "SL": "10",
	"BE": "11", "BB": "12", "MV": "13", "SN": "14", "ST": "15", "TH": "16",
}
