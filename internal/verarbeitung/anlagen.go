package verarbeitung

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"strings"
	"sync"

	"github.com/oepnvnet/server/internal/rohspeicher"
)

// SIRIFM liest den Anlagenstatus (Aufzüge, Fahrtreppen) aus SIRI Facility Monitoring (OpenStation).
// Jeder Statuswechsel wird eine Zeile in anlage_status, eine verschwundene Anlage eine Zeile mit
// vorhanden = 0.
type SIRIFM struct {
	mu sync.Mutex
	b  bestand
}

func NeuSIRIFM() *SIRIFM { return &SIRIFM{b: bestand{}} }

type siriFM struct {
	Bedingungen []struct {
		Ref          string `xml:"FacilityRef"`
		Status       string `xml:"FacilityStatus>Status"`
		Beschreibung string `xml:"FacilityStatus>Description"`
	} `xml:"ServiceDelivery>FacilityMonitoringDelivery>FacilityCondition"`
}

func (p *SIRIFM) Verarbeite(k Kontext, aus Ausgabe) error {
	d := k.Datensatz
	if d.Art != rohspeicher.ArtAntwort || len(d.Inhalt) == 0 {
		return nil
	}
	var s siriFM
	if err := xml.Unmarshal(d.Inhalt, &s); err != nil {
		return fmt.Errorf("SIRI-Anlagenstatus %s ist kein lesbares XML: %w", d.Strom, err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	r := p.b.runde(k.Quelle + "|" + d.Strom)
	for _, b := range s.Bedingungen {
		status, text := strings.TrimSpace(b.Status), strings.TrimSpace(b.Beschreibung)
		if b.Ref == "" || !r.geaendert(b.Ref, fingerabdruck(status, text)) {
			continue
		}
		if err := aus.Fuege("anlage_status", k.Quelle, b.Ref, d.Zeit, uint8(1), status, text); err != nil {
			return err
		}
	}
	return anlagenWeg(k, aus, r)
}

func anlagenWeg(k Kontext, aus Ausgabe, r *runde) error {
	for _, id := range r.ende() {
		if err := aus.Fuege("anlage_status", k.Quelle, id, k.Datensatz.Zeit, uint8(0), "", ""); err != nil {
			return err
		}
	}
	return nil
}

// FaSta liest die Aufzüge und Fahrtreppen der DB-Schnittstelle FaSta: Statuswechsel nach
// anlage_status, geänderte Stammdaten nach anlage.
type FaSta struct {
	mu sync.Mutex
	b  bestand
}

func NeuFaSta() *FaSta { return &FaSta{b: bestand{}} }

type fastaAnlage struct {
	Nummer       json.RawMessage `json:"equipmentnumber"`
	Typ          string          `json:"type"`
	Beschreibung string          `json:"description"`
	X            json.RawMessage `json:"geocoordX"`
	Y            json.RawMessage `json:"geocoordY"`
	Status       string          `json:"state"`
	Erklaerung   string          `json:"stateExplanation"`
	Bahnhof      json.RawMessage `json:"stationnumber"`
	Betreiber    string          `json:"operatorname"`
}

func rohText(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	if s == "null" {
		return ""
	}
	return strings.Trim(s, `"`)
}

func (p *FaSta) Verarbeite(k Kontext, aus Ausgabe) error {
	d := k.Datensatz
	if d.Art != rohspeicher.ArtAntwort || len(d.Inhalt) == 0 {
		return nil
	}
	var liste []fastaAnlage
	if err := json.Unmarshal(d.Inhalt, &liste); err != nil {
		return fmt.Errorf("FaSta-Antwort %s ist keine lesbare Liste von Anlagen: %w", d.Strom, err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	status, stamm := p.b.runde("status|"+d.Strom), p.b.runde("stamm|"+d.Strom)
	for _, a := range liste {
		id := rohText(a.Nummer)
		if id == "" {
			continue
		}
		if status.geaendert(id, fingerabdruck(a.Status, a.Erklaerung)) {
			if err := aus.Fuege("anlage_status", k.Quelle, id, d.Zeit, uint8(1), a.Status, a.Erklaerung); err != nil {
				return err
			}
		}
		lat, lon, bahnhof := flexZahl(a.Y), flexZahl(a.X), rohText(a.Bahnhof)
		if stamm.geaendert(id, fingerabdruck(a.Typ, a.Beschreibung, lat, lon, bahnhof, a.Betreiber)) {
			if err := aus.Fuege("anlage", k.Quelle, id, d.Zeit, uint8(1), a.Typ, a.Beschreibung, lat, lon, bahnhof, a.Betreiber); err != nil {
				return err
			}
		}
	}
	for _, id := range stamm.ende() {
		if err := aus.Fuege("anlage", k.Quelle, id, d.Zeit, uint8(0), "", "", (*float64)(nil), (*float64)(nil), "", ""); err != nil {
			return err
		}
	}
	return anlagenWeg(k, aus, status)
}
