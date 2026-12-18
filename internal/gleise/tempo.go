package gleise

import (
	"math"
	"strconv"
	"strings"

	"github.com/paulmach/osm"
)

// Tempo der Wege: je Kante die erlaubte Geschwindigkeit in km/h nach maxspeed von OpenStreetMap. Fehlt das Merkmal,
// gilt die Vorgabe in Deutschland nach Art des Wegs (innerorts 50, außerorts 100). Die Fahrzeugkarte bewegt die
// Fahrzeuge damit: langsam in der Tempo-30-Zone, schnell auf freier Strecke.

// Fassung der gespeicherten Netze: 2, seit Kanten das Tempo tragen, 3 seit sie Einbahnstraßen kennen; ältere Netze
// werden neu aus den Auszügen gelesen. Gleise brauchen nur 2 (ihre Kanten haben keine Richtung).
const NetzFassung = 3

func netzFassungFuer(f Filter) int {
	if f.schluessel() == "highway" {
		return NetzFassung
	}
	return 2
}

// Fassung der Streckendateien: 2 mit Tempo, 3 mit Kurven im Tempo, 4 mit eigenem Verlauf je Richtung, wo er abweicht;
// Strecken älterer Dateien werden neu gelegt.
const Fassung = 4

// Höchstgeschwindigkeit der Fahrzeuge: Busse außerorts 80, auf der Autobahn 100 (Tempo-100-Zulassung); Straßenbahnen
// auf Straßenbahngleisen 70.
const (
	busHoechst         = 80
	busAutobahnHoechst = 100
	tramHoechst        = 70
)

// Werte für Merkmale ohne Zahl.
const (
	tempoSchritt    = 7   // walk: Schrittgeschwindigkeit
	tempoOhneGrenze = 130 // none: Richtgeschwindigkeit auf der Autobahn
	tempoInnerorts  = 50
	tempoAusserorts = 100
)

// LiesTempo liest einen Wert von maxspeed und verwandten Merkmalen: Zahl in km/h, "30 mph", "walk", "none",
// Länderkürzel wie "DE:urban", "DE:rural", "DE:zone30", "DE:zone:30", "DE:living_street". Mehrere Werte (mit ;
// getrennt): der kleinste. false, wenn der Wert keine Geschwindigkeit nennt (signals, variable, leer).
func LiesTempo(s string) (float64, bool) {
	best, ok := 0.0, false
	for _, teil := range strings.Split(s, ";") {
		if v, gut := liesEinTempo(teil); gut && (!ok || v < best) {
			best, ok = v, true
		}
	}
	return best, ok
}

func liesEinTempo(s string) (float64, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return 0, false
	}
	switch s {
	case "walk":
		return tempoSchritt, true
	case "none":
		return tempoOhneGrenze, true
	}
	if land, art, ok := strings.Cut(s, ":"); ok && len(land) == 2 {
		return tempoNachArt(land, art)
	}
	faktor := 1.0
	switch {
	case strings.HasSuffix(s, "mph"):
		s, faktor = strings.TrimSuffix(s, "mph"), 1.609344
	case strings.HasSuffix(s, "km/h"):
		s = strings.TrimSuffix(s, "km/h")
	case strings.HasSuffix(s, "kmh"):
		s = strings.TrimSuffix(s, "kmh")
	case strings.HasSuffix(s, "kph"):
		s = strings.TrimSuffix(s, "kph")
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || v <= 0 || v > 400 {
		return 0, false
	}
	return v * faktor, true
}

// tempoNachArt liest Werte wie urban, rural, motorway, zone30, zone:30, 30, living_street (nach dem Länderkürzel).
func tempoNachArt(land, art string) (float64, bool) {
	switch art {
	case "urban":
		return tempoInnerorts, true
	case "rural":
		if land == "de" || land == "at" {
			return tempoAusserorts, true
		}
		return 80, true
	case "motorway":
		return tempoOhneGrenze, true
	case "trunk":
		return tempoAusserorts, true
	case "living_street", "pedestrian_zone", "walk":
		if art == "living_street" {
			return 10, true
		}
		return tempoSchritt, true
	case "bicycle_road", "cyclestreet":
		return 30, true
	}
	zahl := strings.TrimPrefix(strings.TrimPrefix(art, "zone"), ":")
	if v, err := strconv.ParseFloat(zahl, 64); err == nil && v > 0 && v <= 200 {
		return v, true
	}
	return 0, false
}

// TempoVon liefert die Geschwindigkeit eines Wegs in km/h: maxspeed (sonst das kleinere aus maxspeed:forward und
// :backward, sonst maxspeed:type, zone:maxspeed, zone:traffic, source:maxspeed), sonst die Vorgabe nach Art des Wegs.
// schluessel ist das Merkmal der Art (railway oder highway). Danach gelten die Grenzen der Fahrzeuge: Busse auf
// Straßen höchstens 80 (Autobahn 100), Straßenbahngleise höchstens 70.
func TempoVon(schluessel string, t osm.Tags) uint8 {
	art := t.Find(schluessel)
	v, ok := LiesTempo(t.Find("maxspeed"))
	if !ok {
		f, okF := LiesTempo(t.Find("maxspeed:forward"))
		b, okB := LiesTempo(t.Find("maxspeed:backward"))
		switch {
		case okF && okB:
			v, ok = math.Min(f, b), true
		case okF:
			v, ok = f, true
		case okB:
			v, ok = b, true
		}
	}
	for _, k := range []string{"maxspeed:type", "zone:maxspeed", "zone:traffic", "source:maxspeed"} {
		if ok {
			break
		}
		v, ok = LiesTempo(t.Find(k))
	}
	if !ok {
		v = tempoVorgabe(schluessel, art, t)
	}
	switch {
	case schluessel == "highway" && (art == "motorway" || art == "motorway_link"):
		v = math.Min(v, busAutobahnHoechst)
	case schluessel == "highway":
		v = math.Min(v, busHoechst)
	case art == "tram":
		v = math.Min(v, tramHoechst)
	}
	return uint8(max(1, min(255, math.Round(v))))
}

// tempoVorgabe ist die Geschwindigkeit eines Wegs ohne maxspeed, nach den Regeln in Deutschland.
func tempoVorgabe(schluessel, art string, t osm.Tags) float64 {
	if schluessel != "highway" {
		switch art {
		case "rail":
			if t.Find("service") != "" { // Abstell-, Verbindungs- und Anschlussgleise
				return 40
			}
			return 100
		case "light_rail":
			return 80
		case "subway":
			return 70
		case "tram":
			return 50
		case "narrow_gauge":
			return 50
		case "funicular":
			return 20
		}
		return 80
	}
	switch art {
	case "living_street":
		return 10
	case "service":
		return 20
	case "residential", "busway", "bus_guideway", "road":
		return tempoInnerorts
	case "motorway":
		return tempoOhneGrenze
	case "motorway_link", "trunk_link":
		return 80
	}
	if innerorts(t) {
		return tempoInnerorts
	}
	return tempoAusserorts
}

// innerorts schätzt für Straßen ohne Angabe, ob sie im Ort liegen: Gehweg oder Beleuchtung gibt es fast nur dort.
func innerorts(t osm.Tags) bool {
	for _, k := range []string{"sidewalk", "sidewalk:both", "sidewalk:left", "sidewalk:right"} {
		switch t.Find(k) {
		case "both", "left", "right", "separate", "yes":
			return true
		}
	}
	return t.Find("lit") == "yes"
}

// Lauf ist ein Stück eines Wegs mit gleicher Geschwindigkeit.
type Lauf struct {
	Meter float64
	Kmh   uint8
}

// mindestLauf: kürzere Läufe gehen im Nachbarn auf (Kreuzungen, kurze Stücke an Haltestellen).
const mindestLauf = 50.0

// FasseLaeufe legt gleiche Geschwindigkeiten hintereinander zusammen und lässt Läufe unter mindest Metern im längeren
// Nachbarn aufgehen. Die Summe der Meter bleibt gleich.
func FasseLaeufe(l []Lauf, mindest float64) []Lauf {
	aus := make([]Lauf, 0, len(l))
	for _, x := range l {
		if x.Meter > 0 {
			aus = append(aus, x)
		}
	}
	if len(aus) == 0 && len(l) > 0 {
		aus = append(aus, Lauf{0, l[0].Kmh})
	}
	verbinde := func() {
		n := 0
		for _, x := range aus {
			if n > 0 && aus[n-1].Kmh == x.Kmh {
				aus[n-1].Meter += x.Meter
				continue
			}
			aus[n] = x
			n++
		}
		aus = aus[:n]
	}
	verbinde()
	for len(aus) > 1 {
		k := -1
		for i, x := range aus {
			if x.Meter < mindest && (k < 0 || x.Meter < aus[k].Meter) {
				k = i
			}
		}
		if k < 0 {
			break
		}
		// in den längeren Nachbarn
		j := k - 1
		if j < 0 || (k+1 < len(aus) && aus[k+1].Meter > aus[j].Meter) {
			j = k + 1
		}
		aus[j].Meter += aus[k].Meter
		aus = append(aus[:k], aus[k+1:]...)
		verbinde()
	}
	return aus
}

// TempoListe schreibt Läufe für Datei und Antwort: Meter (gerundet) und km/h im Wechsel.
func TempoListe(l []Lauf) []int {
	if len(l) == 0 {
		return nil
	}
	aus := make([]int, 0, 2*len(l))
	for _, x := range l {
		aus = append(aus, int(math.Round(x.Meter)), int(x.Kmh))
	}
	return aus
}
