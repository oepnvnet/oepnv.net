package gleise

import (
	"math"

	"github.com/paulmach/osm"
)

// Richtungen der Kanten.
const (
	beideRichtungen = 0
	nurVorwaerts    = 1 // von A nach B, in der Reihenfolge der Punkte des Wegs
	nurRueckwaerts  = 2
)

// RichtungVon liefert, in welche Richtung ein Bus einen Weg befahren darf: oneway (yes, 1, true, -1), Kreisverkehre und
// Autobahnen sind Einbahnstraßen, außer oneway=no; oneway:bus=no oder oneway:psv=no erlauben Bussen beide Richtungen.
// Gleise haben keine Richtung.
func RichtungVon(schluessel string, t osm.Tags) uint8 {
	if schluessel != "highway" {
		return beideRichtungen
	}
	for _, k := range []string{"oneway:bus", "oneway:psv"} {
		if t.Find(k) == "no" {
			return beideRichtungen
		}
	}
	switch t.Find("oneway") {
	case "yes", "1", "true":
		return nurVorwaerts
	case "-1", "reverse":
		return nurRueckwaerts
	case "no", "false", "0", "reversible", "alternating":
		return beideRichtungen
	}
	art := t.Find("highway")
	if t.Find("junction") == "roundabout" || t.Find("junction") == "circular" || art == "motorway" || art == "motorway_link" {
		return nurVorwaerts
	}
	return beideRichtungen
}

// vorwaerts meldet, ob die Kante von A nach B befahren werden darf; rueckwaerts von B nach A.
func (k *Kante) vorwaerts() bool   { return k.Richtung != nurRueckwaerts }
func (k *Kante) rueckwaerts() bool { return k.Richtung != nurVorwaerts }

// richtungAbweichung: so weit (Meter) darf der Verlauf der Gegenrichtung vom umgedrehten Verlauf der Hinrichtung
// abweichen, ohne dass er gespeichert wird.
const richtungAbweichung = 3.0

// WeichtAb meldet, ob ein Punkt von a weiter als grenze Meter vom Linienzug b liegt oder umgekehrt (beide in derselben
// Richtung). Gesucht wird jeweils ab der zuletzt passenden Stelle, so bleibt es bei ähnlichen Verläufen fast linear.
func WeichtAb(a, b []Punkt, grenze float64) bool {
	return einseitig(a, b, grenze) || einseitig(b, a, grenze)
}

func einseitig(a, b []Punkt, grenze float64) bool {
	if len(a) == 0 || len(b) == 0 {
		return len(a) != len(b)
	}
	if len(b) == 1 {
		b = []Punkt{b[0], b[0]}
	}
	j := 0
	for _, p := range a {
		gefunden := false
		// erst vorwärts ab der letzten Stelle, dann den Rest
		for d := 0; d < len(b)-1 && !gefunden; d++ {
			for _, i := range [2]int{j + d, j - d} {
				if i < 0 || i >= len(b)-1 {
					continue
				}
				if abstandZuStrecke(p, b[i], b[i+1]) <= grenze {
					j, gefunden = i, true
					break
				}
			}
		}
		if !gefunden {
			return true
		}
	}
	return false
}

// abstandZuStrecke liefert den Abstand (Meter) von p zur Strecke a–b, in einer örtlichen Ebene.
func abstandZuStrecke(p, a, b Punkt) float64 {
	kx := math.Cos(p[0]*math.Pi/180) * 111_320
	const ky = 110_574.0
	ax, ay := (a[1]-p[1])*kx, (a[0]-p[0])*ky
	bx, by := (b[1]-p[1])*kx, (b[0]-p[0])*ky
	dx, dy := bx-ax, by-ay
	t := 0.0
	if l := dx*dx + dy*dy; l > 0 {
		t = math.Max(0, math.Min(1, -(ax*dx+ay*dy)/l))
	}
	return math.Hypot(ax+t*dx, ay+t*dy)
}
