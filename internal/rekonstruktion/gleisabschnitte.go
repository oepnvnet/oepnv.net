package rekonstruktion

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/oepnvnet/server/internal/gleise"
)

// LiesFahrplanDateiVon liest eine Fahrplandatei (.fsplan) ohne Abgleich mit Version und Einstellungen, etwa um die
// Strecken der Karte abseits des Servers zu rechnen.
func LiesFahrplanDateiVon(pfad string, zone *time.Location) (*Fahrplan, error) {
	f, err := os.Open(pfad)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	kennung := make([]byte, len(fahrplanDateiKennung)+4)
	if _, err := io.ReadFull(f, kennung); err != nil || string(kennung[:len(fahrplanDateiKennung)]) != fahrplanDateiKennung {
		return nil, fmt.Errorf("%s ist keine Fahrplandatei im Format %q", pfad, strings.TrimSpace(fahrplanDateiKennung))
	}
	n := int(kennung[len(kennung)-4]) | int(kennung[len(kennung)-3])<<8 | int(kennung[len(kennung)-2])<<16 | int(kennung[len(kennung)-1])<<24
	if n > 1<<20 {
		return nil, fmt.Errorf("Kopf der Fahrplandatei %s zu groß", pfad)
	}
	k := make([]byte, n)
	if _, err := io.ReadFull(f, k); err != nil {
		return nil, err
	}
	var kopf fahrplanDateiKopf
	if err := json.Unmarshal(k, &kopf); err != nil {
		return nil, fmt.Errorf("Kopf der Fahrplandatei %s nicht lesbar: %w", pfad, err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	return liesFahrplanDatei(f, kopf.Quelle, kopf.Version, kopf.Abdruck, zone)
}

// GleisAbschnitte liefert die Paare aufeinanderfolgender Halte der Fahrten in den Verkehrsklassen, je Paar von
// Stationen das Paar von Bahnsteigen mit den meisten Fahrten, wie die Abfrage des Dienstes gleise in ClickHouse.
// jeRichtung: je Richtung ein Abschnitt mit den Bahnsteigen dieser Richtung (Straßen: Einbahnstraßen, getrennte
// Fahrbahnen, Halte auf beiden Seiten); sonst einer je Paar von Stationen.
func (p *Fahrplan) GleisAbschnitte(klassen []string, jeRichtung bool) []gleise.Abschnitt {
	type paar struct{ a, b int32 }
	type bester struct {
		a    gleise.Abschnitt
		zahl int
		k    paar // Bahnsteige, bei gleicher Zahl gilt das kleinere Paar
	}
	zahl := map[paar]int{}
	typen := map[paar][]uint16{}
	for f := range p.Fahrten {
		typ := p.Linien[p.Fahrten[f].Linie].Typ
		if !slices.Contains(klassen, Verkehrsklasse(typ)) {
			continue
		}
		s, e := p.Positionen(int32(f))
		for i := s + 1; i < e; i++ {
			x, y := p.HaltIdx[i-1], p.HaltIdx[i]
			if x == y {
				continue
			}
			k := paar{x, y}
			zahl[k]++
			if !slices.Contains(typen[k], typ) {
				typen[k] = append(typen[k], typ)
			}
		}
	}
	je := map[paar]*bester{}
	for k, n := range zahl {
		sa, sb := ort(p, k.a), ort(p, k.b)
		if sa == sb {
			continue
		}
		s := paar{min(sa, sb), max(sa, sb)}
		if jeRichtung {
			s = paar{sa, sb}
		}
		x := je[s]
		if x == nil || n > x.zahl || (n == x.zahl && (k.a < x.k.a || (k.a == x.k.a && k.b < x.k.b))) {
			ha, hb := p.Halte[k.a], p.Halte[k.b]
			neu := &bester{gleise.Abschnitt{Von: p.Halte[sa].ID, Nach: p.Halte[sb].ID, VonP: gleise.Punkt{ha.Lat, ha.Lon},
				NachP: gleise.Punkt{hb.Lat, hb.Lon}, VonName: p.Halte[sa].Name, NachName: p.Halte[sb].Name}, n, k}
			if x != nil {
				neu.a.Typen = x.a.Typen
			}
			x = neu
			je[s] = x
		}
		for _, t := range typen[k] {
			if !slices.Contains(x.a.Typen, t) {
				x.a.Typen = append(x.a.Typen, t)
			}
		}
	}
	aus := make([]gleise.Abschnitt, 0, len(je))
	for _, x := range je {
		aus = append(aus, x.a)
	}
	slices.SortFunc(aus, func(x, y gleise.Abschnitt) int {
		if x.Von != y.Von {
			return strings.Compare(x.Von, y.Von)
		}
		return strings.Compare(x.Nach, y.Nach)
	})
	return aus
}
