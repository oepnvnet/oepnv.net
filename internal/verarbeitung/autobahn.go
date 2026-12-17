package verarbeitung

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/oepnvnet/server/internal/rohspeicher"
)

// Autobahn liest die Dienste der Autobahn-API (Baustellen, Warnungen, Sperrungen, Ladesäulen,
// Lkw-Parkplätze, Webcams) je Autobahn. Jede Änderung eines Ereignisses wird eine Zeile in
// autobahn_ereignis, ein verschwundenes Ereignis eine Zeile mit vorhanden = 0. Andere Antworten,
// etwa die Liste der Autobahnen, landen als Dokument.
type Autobahn struct {
	mu  sync.Mutex
	b   bestand
	dok *Dokument
}

func NeuAutobahn() *Autobahn { return &Autobahn{b: bestand{}, dok: NeuDokument()} }

var autobahnStrom = regexp.MustCompile(`/autobahn/([^/]+)/services/([^/?#]+)`)

type autobahnEreignis struct {
	Identifier     string          `json:"identifier"`
	Title          string          `json:"title"`
	Subtitle       string          `json:"subtitle"`
	Description    []string        `json:"description"`
	DisplayType    string          `json:"display_type"`
	IsBlocked      json.RawMessage `json:"isBlocked"`
	Future         json.RawMessage `json:"future"`
	StartTimestamp string          `json:"startTimestamp"`
	Coordinate     struct {
		Lat         json.RawMessage `json:"lat"`
		Long        json.RawMessage `json:"long"`
		Coordinates []float64       `json:"coordinates"` // GeoJSON-Punkt: Länge, Breite
	} `json:"coordinate"`
}

func (p *Autobahn) Verarbeite(k Kontext, aus Ausgabe) error {
	d := k.Datensatz
	if d.Art != rohspeicher.ArtAntwort || len(d.Inhalt) == 0 {
		return nil
	}
	m := autobahnStrom.FindStringSubmatch(d.Strom)
	if m == nil || !strings.HasPrefix(d.Strom, "http") {
		return p.dok.Verarbeite(k, aus)
	}
	autobahn, dienst := m[1], m[2]
	var huelle map[string]json.RawMessage
	if err := json.Unmarshal(d.Inhalt, &huelle); err != nil {
		return fmt.Errorf("Autobahn-Antwort %s ist kein lesbares JSON: %w", d.Strom, err)
	}
	var liste []json.RawMessage
	gefunden := false
	for _, roh := range huelle {
		if json.Unmarshal(roh, &liste) == nil {
			gefunden = true
			break
		}
	}
	if !gefunden {
		return fmt.Errorf("Autobahn-Antwort %s enthält keine Liste von Ereignissen", d.Strom)
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	r := p.b.runde(d.Strom)
	for _, roh := range liste {
		var e autobahnEreignis
		if err := json.Unmarshal(roh, &e); err != nil {
			return fmt.Errorf("Ereignis in %s ist nicht lesbar: %w", d.Strom, err)
		}
		if e.Identifier == "" || !r.geaendert(e.Identifier, fingerabdruck(roh)) {
			continue
		}
		lat, lon := flexZahl(e.Coordinate.Lat), flexZahl(e.Coordinate.Long)
		if lat == nil && len(e.Coordinate.Coordinates) == 2 {
			lon, lat = zeiger(e.Coordinate.Coordinates[0]), zeiger(e.Coordinate.Coordinates[1])
		}
		if err := aus.Fuege("autobahn_ereignis", k.Quelle, dienst, autobahn, e.Identifier, d.Zeit, uint8(1), e.DisplayType,
			strings.TrimSpace(e.Title), strings.TrimSpace(e.Subtitle), strings.Join(e.Description, "\n"), lat, lon,
			flexBool(e.IsBlocked), flexBool(e.Future), textZeit(e.StartTimestamp, k.Zone), string(roh)); err != nil {
			return err
		}
	}
	for _, id := range r.ende() {
		if err := aus.Fuege("autobahn_ereignis", k.Quelle, dienst, autobahn, id, d.Zeit, uint8(0), "", "", "", "",
			(*float64)(nil), (*float64)(nil), uint8(0), uint8(0), (*time.Time)(nil), ""); err != nil {
			return err
		}
	}
	return nil
}
