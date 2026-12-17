package einstellungen

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// FahrzeugKlassen sind die Verkehrsklassen der Karte; "alle" in karte_fahrzeuge_stufen steht für alle.
var FahrzeugKlassen = []string{"zug", "sbahn", "stadtbahn", "bus", "faehre", "sonst"}

// FahrzeugStufe ist eine Stufe der Fahrzeugkarte: ab der Kartenzoomstufe AbZoom fragt die Seite Kacheln der Zoomstufe
// KachelZoom; Fahrzeuge der Klassen kommen einzeln, alle anderen als Zahl je Zelle.
type FahrzeugStufe struct {
	AbZoom     int      `json:"ab_zoom"`
	KachelZoom int      `json:"kachel_zoom"`
	Klassen    []string `json:"klassen"`
}

// FahrzeugStufen liest auskunft.karte_fahrzeuge_stufen ("ab_zoom|kachel_zoom|klassen", aufsteigend).
func (a Auskunft) FahrzeugStufen() ([]FahrzeugStufe, error) {
	var aus []FahrzeugStufe
	for i, e := range a.KarteFahrzeugeStufen {
		t := strings.Split(e, "|")
		if len(t) != 3 {
			return nil, fmt.Errorf("auskunft.karte_fahrzeuge_stufen: %q braucht drei Teile ab_zoom|kachel_zoom|klassen, etwa \"8|8|zug,sbahn\".", e)
		}
		ab, err1 := strconv.Atoi(strings.TrimSpace(t[0]))
		kz, err2 := strconv.Atoi(strings.TrimSpace(t[1]))
		if err1 != nil || err2 != nil || ab < 0 || ab > 22 || kz < 0 || kz > 16 {
			return nil, fmt.Errorf("auskunft.karte_fahrzeuge_stufen: %q: ab_zoom 0 bis 22 und kachel_zoom 0 bis 16 als ganze Zahlen angeben.", e)
		}
		s := FahrzeugStufe{AbZoom: ab, KachelZoom: kz}
		for _, k := range strings.Split(t[2], ",") {
			k = strings.TrimSpace(k)
			switch {
			case k == "alle":
				s.Klassen = slices.Clone(FahrzeugKlassen)
			case slices.Contains(FahrzeugKlassen, k):
				if !slices.Contains(s.Klassen, k) {
					s.Klassen = append(s.Klassen, k)
				}
			default:
				return nil, fmt.Errorf("auskunft.karte_fahrzeuge_stufen: Klasse %q in %q ist unbekannt; erlaubt sind %s oder alle.", k, e, strings.Join(FahrzeugKlassen, ", "))
			}
		}
		if i == 0 && ab != 0 {
			return nil, fmt.Errorf("auskunft.karte_fahrzeuge_stufen: die erste Stufe muss bei Zoom 0 beginnen (%q).", e)
		}
		if i > 0 && (ab <= aus[i-1].AbZoom || kz < aus[i-1].KachelZoom) {
			return nil, fmt.Errorf("auskunft.karte_fahrzeuge_stufen: Stufen aufsteigend angeben; %q folgt auf ab_zoom %d, kachel_zoom %d.", e, aus[i-1].AbZoom, aus[i-1].KachelZoom)
		}
		aus = append(aus, s)
	}
	if len(aus) == 0 {
		return nil, fmt.Errorf("auskunft.karte_fahrzeuge_stufen ist leer; mindestens eine Stufe angeben, etwa [\"0|10|alle\"].")
	}
	return aus, nil
}
