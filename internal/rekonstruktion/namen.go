package rekonstruktion

import (
	"strings"
	"sync"
	"unicode"
)

// Kürzel in Haltestellennamen und Eingaben, für die Suche ausgeschrieben.
var kuerzel = map[string]string{"hbf": "hauptbahnhof", "bf": "bahnhof", "bhf": "bahnhof", "str": "straße", "pl": "platz"}

// bahnhofsWoerter machen eine Eingabe zur Suche nach einem Bahnhof.
var bahnhofsWoerter = map[string]bool{"bahnhof": true, "hauptbahnhof": true}

func woerter(s string) []string {
	f := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	for i, w := range f {
		if l, ok := kuerzel[w]; ok {
			f[i] = l
		}
	}
	return f
}

// namenIndex hält die Wörter der Haltestellennamen und, sobald bekannt, die Wörter ihrer Gemeinden.
type namenIndex struct {
	woerter [][]string
	art     []uint8 // je Halt: mitBahnhof, mitHauptbahnhof, nurBahnhof

	mu       sync.Mutex
	gemeinde map[int32][]string // je Halt, erst bei einer Suche bestimmt
}

// Gemeindename liefert den Namen der Gemeinde an einer Stelle (BKG VG250); bereit ist false, solange die Grenzen
// fehlen.
type Gemeindename func(lat, lon float64) (name string, bereit bool)

// gemeindeWoerter liefert die Wörter der Gemeinde eines Halts, einmal je Halt bestimmt; nil ohne Grenzen.
func (n *Netz) gemeindeWoerter(h int32) []string {
	g := n.gemeinde
	if g == nil {
		return nil
	}
	ix := n.namen
	ix.mu.Lock()
	w, ok := ix.gemeinde[h]
	ix.mu.Unlock()
	if ok {
		return w
	}
	name, bereit := g(n.p.Halte[h].Lat, n.p.Halte[h].Lon)
	if !bereit {
		return nil // Grenzen noch nicht geladen: später erneut
	}
	w = woerter(name)
	ix.mu.Lock()
	if ix.gemeinde == nil {
		ix.gemeinde = map[int32][]string{}
	}
	ix.gemeinde[h] = w
	ix.mu.Unlock()
	return w
}

// Bahnhofswörter im Namen eines Halts, beim Bauen bestimmt: die Suche fragt sie für jeden Halt.
const (
	mitBahnhof      uint8 = 1 << iota // „Bahnhof“
	mitHauptbahnhof                   // „Hauptbahnhof“
	nurBahnhof                        // der Name besteht nur aus diesen Wörtern
)

func baueNamen(p *Fahrplan) *namenIndex {
	ix := &namenIndex{woerter: make([][]string, len(p.Halte)), art: make([]uint8, len(p.Halte))}
	for i, h := range p.Halte {
		w := woerter(h.Name)
		ix.woerter[i] = w
		art := nurBahnhof
		for _, x := range w {
			switch x {
			case "bahnhof":
				art |= mitBahnhof
			case "hauptbahnhof":
				art |= mitHauptbahnhof
			default:
				art &^= nurBahnhof
			}
		}
		if len(w) > 0 {
			ix.art[i] = art
		}
	}
	return ix
}

// SucheHalt findet den Halt, dessen Name am besten zur Eingabe passt. Jedes Wort der Eingabe
// (außer Bahnhof/Hauptbahnhof) muss Anfang eines Wortes im Namen sein oder, wenn der Name ein Wort der Eingabe
// trägt, im Namen seiner Gemeinde stehen: Der VVS nennt den Stuttgarter Hauptbahnhof nur „Hauptbahnhof“, und
// „Stuttgart Hbf“ fand sonst „Stadtwerke Stuttgart“. Bevorzugt werden genaue Treffer, Stationen und, wenn nach
// einem Bahnhof gefragt ist, Halte mit Zügen.
func (n *Netz) SucheHalt(text string) (int32, bool) {
	q := woerter(text)
	var pflicht []string
	bahnhof := false
	gefragt := map[string]bool{}
	for _, w := range q {
		if bahnhofsWoerter[w] {
			bahnhof = true
			gefragt[w] = true
		} else {
			pflicht = append(pflicht, w)
		}
	}
	if len(pflicht) == 0 {
		return -1, false
	}
	var gefragtArt uint8 // Bahnhofswörter der Eingabe als Bits wie namenIndex.art
	if gefragt["bahnhof"] {
		gefragtArt |= mitBahnhof
	}
	if gefragt["hauptbahnhof"] {
		gefragtArt |= mitHauptbahnhof
	}
	best, bestWert := int32(-1), -1.0
	for i, nw := range n.namen.woerter {
		if len(nw) == 0 || (!n.bedient[i] && !n.station[i]) {
			continue
		}
		wert := 0.0
		fehlt := 0 // Wörter, die der Name nicht trägt
		for _, w := range pflicht {
			if treffer := wortTreffer(nw, w, 10, 4); treffer > 0 {
				wert += treffer
			} else {
				fehlt++
			}
		}
		// nur die Stadt gefragt und der Halt ist ihr Bahnhof: ein Halt mit Zügen, dessen Name nur aus den gefragten
		// Wörtern und Bahnhof/Hauptbahnhof besteht („Göttingen“, „Ulm Hauptbahnhof“, beim VVS nur „Hauptbahnhof“)
		art := n.namen.art[i]
		stadtBahnhof := false
		if !bahnhof && n.bahn[i] {
			switch fehlt {
			case len(pflicht):
				stadtBahnhof = art&nurBahnhof != 0
			case 0:
				stadtBahnhof = nurStadtUndBahnhof(nw, pflicht)
			}
		}
		if fehlt > 0 {
			// die Gemeinde nur für Halte, deren Name schon ein Wort der Eingabe trägt (sonst jeder Halt Deutschlands)
			if fehlt == len(pflicht) && !stadtBahnhof && art&gefragtArt == 0 {
				continue
			}
			gw := n.gemeindeWoerter(int32(i))
			passt := true
			for _, w := range pflicht {
				if wortTreffer(nw, w, 10, 4) > 0 {
					continue
				}
				treffer := wortTreffer(gw, w, 8, 3)
				if treffer == 0 {
					passt = false
					break
				}
				wert += treffer
			}
			if !passt {
				continue
			}
		}
		for _, x := range nw {
			switch {
			case gefragt[x]: // genau das gefragte Wort, etwa Hauptbahnhof
				wert += 12
			case bahnhofsWoerter[x] && bahnhof:
				wert += 2
			}
		}
		if stadtBahnhof {
			wert += 12
			if art&mitHauptbahnhof != 0 {
				wert += 2
			}
		}
		if (bahnhof || stadtBahnhof) && n.bahn[i] {
			wert += 15
		}
		if n.station[i] {
			wert += 3
		}
		wert -= 0.5 * float64(len(nw)-len(pflicht)) // kürzere Namen passen genauer
		if wert > bestWert {
			best, bestWert = int32(i), wert
		}
	}
	return best, best >= 0
}

// nurStadtUndBahnhof meldet, ob jedes Wort des Namens Bahnhof/Hauptbahnhof ist oder mit einem gefragten beginnt.
func nurStadtUndBahnhof(namen, pflicht []string) bool {
	for _, x := range namen {
		if bahnhofsWoerter[x] {
			continue
		}
		gefunden := false
		for _, w := range pflicht {
			if strings.HasPrefix(x, w) {
				gefunden = true
				break
			}
		}
		if !gefunden {
			return false
		}
	}
	return true
}

// wortTreffer wertet ein Wort der Eingabe gegen die Wörter eines Namens: genau, als Anfang eines Wortes, sonst 0.
func wortTreffer(namen []string, w string, genau, anfang float64) float64 {
	t := 0.0
	for _, x := range namen {
		if x == w {
			return genau
		}
		if strings.HasPrefix(x, w) {
			t = anfang
		}
	}
	return t
}
