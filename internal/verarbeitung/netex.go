package verarbeitung

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"sync"

	"github.com/oepnvnet/server/internal/rohspeicher"
)

// NeTEx liest Bahnhöfe (StopPlace) aus den NeTEx-Daten von OpenStation. Jede Änderung eines
// Bahnhofs wird eine Zeile in netex_bahnhof mit den wichtigsten Kennungen, ein verschwundener Bahnhof
// eine Zeile mit vorhanden = 0. Das vollständige XML bleibt im Rohspeicher; die Datei hat entpackt rund
// 300 MB, deshalb zählt der Fingerabdruck direkt über die Bytes jedes Bahnhofs, ohne Kopie.
type NeTEx struct {
	mu sync.Mutex
	b  bestand
}

func NeuNeTEx() *NeTEx { return &NeTEx{b: bestand{}} }

type netexStopPlace struct {
	ID   string `xml:"id,attr"`
	Keys []struct {
		Key   string `xml:"Key"`
		Value string `xml:"Value"`
	} `xml:"keyList>KeyValue"`
	Name struct {
		Text    string `xml:",chardata"`
		Innen   string `xml:"Text"`
		Sprache string `xml:"lang,attr"`
	} `xml:"Name"`
	PrivateCodes []struct {
		Typ  string `xml:"type,attr"`
		Wert string `xml:",chardata"`
	} `xml:"privateCodes>PrivateCode"`
	PrivateCode string      `xml:"PrivateCode"`
	Lat         string      `xml:"Centroid>Location>Latitude"`
	Lon         string      `xml:"Centroid>Location>Longitude"`
	Ort         string      `xml:"PostalAddress>Town"`
	PLZ         string      `xml:"PostalAddress>PostCode"`
	Strasse     string      `xml:"PostalAddress>Street"`
	Typ         string      `xml:"StopPlaceType"`
	Steige      []netexQuay `xml:"quays>Quay"`
}

// netexQuay ist ein Bahnsteig, eine Bahnsteigkante (railPlatform, mit ParentQuayRef) oder ein Abschnitt
// (railPlatformSector).
type netexQuay struct {
	ID     string `xml:"id,attr"`
	Name   string `xml:"Name"`
	Schild string `xml:"PlateCode"`
	Art    string `xml:"QuayType"`
	Eltern struct {
		Ref string `xml:"ref,attr"`
	} `xml:"ParentQuayRef"`
	Hoehe  string `xml:"PlatformHeight"`
	Laenge string `xml:"Length"`
	Breite string `xml:"Width"`
	Lage   string `xml:"Covered"`
	Licht  string `xml:"Lighting"`
	Zugang struct {
		Stufenfrei    string `xml:"StepFreeAccess"`
		Rollstuhl     string `xml:"WheelchairAccess"`
		Leitsystem    string `xml:"TactileGuidanceAvailable"`
		Ansagen       string `xml:"AudibleSignalsAvailable"`
		Anzeigen      string `xml:"VisualSignsAvailable"`
		EbenerZustieg string `xml:"LevelAccessIntoVehicle"`
	} `xml:"AccessibilityAssessment>limitations>AccessibilityLimitation"`
	Schutz []struct{} `xml:"equipmentPlaces>EquipmentPlace>placeEquipments>ShelterEquipmentRef"`
}

func (p *NeTEx) Verarbeite(k Kontext, aus Ausgabe) error {
	d := k.Datensatz
	if d.Art != rohspeicher.ArtAntwort || len(d.Inhalt) == 0 {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	r := p.b.runde(k.Quelle + "|" + d.Strom)
	dec := xml.NewDecoder(bytes.NewReader(d.Inhalt))
	for {
		vorher := dec.InputOffset()
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("NeTEx-Daten %s sind kein lesbares XML: %w", d.Strom, err)
		}
		start, ok := tok.(xml.StartElement)
		if !ok || start.Name.Local != "StopPlace" {
			continue
		}
		var s netexStopPlace
		if err := dec.DecodeElement(&s, &start); err != nil {
			return fmt.Errorf("Bahnhof in den NeTEx-Daten %s ist nicht lesbar: %w", d.Strom, err)
		}
		if s.ID == "" || !r.geaendert(s.ID, fingerabdruck(d.Inhalt[vorher:dec.InputOffset()])) {
			continue
		}
		if err := p.schreibe(k, aus, s); err != nil {
			return err
		}
	}
	for _, id := range r.ende() {
		if err := aus.Fuege("netex_bahnhof", k.Quelle, id, d.Zeit, uint8(0), "", (*uint32)(nil), "", "", "", "", "", "",
			(*float64)(nil), (*float64)(nil), []string{}); err != nil {
			return err
		}
	}
	return nil
}

func (p *NeTEx) schreibe(k Kontext, aus Ausgabe, s netexStopPlace) error {
	var eva *uint32
	var ds100 string
	for _, kv := range s.Keys {
		switch kv.Key {
		case "EVA":
			if n, err := strconv.ParseUint(strings.TrimSpace(kv.Value), 10, 32); err == nil {
				eva = zeiger(uint32(n))
			}
		case "RIL", "DS100":
			ds100 = strings.TrimSpace(kv.Value)
		}
	}
	stada := strings.TrimSpace(s.PrivateCode)
	for _, c := range s.PrivateCodes {
		if strings.Contains(c.Typ, "stada") {
			stada = strings.TrimSpace(c.Wert)
		}
	}
	name := strings.TrimSpace(s.Name.Innen)
	if name == "" {
		name = strings.TrimSpace(s.Name.Text)
	}
	steige := []string{}
	for _, q := range s.Steige {
		steige = append(steige, strings.TrimSpace(q.Name))
	}
	lat, lon := flexZahl([]byte(s.Lat)), flexZahl([]byte(s.Lon))
	if err := aus.Fuege("netex_bahnhof", k.Quelle, s.ID, k.Datensatz.Zeit, uint8(1), name, eva, ds100, stada, s.Typ,
		strings.TrimSpace(s.Ort), strings.TrimSpace(s.PLZ), strings.TrimSpace(s.Strasse), lat, lon, steige); err != nil {
		return err
	}
	return schreibeSteige(k, aus, s)
}

// schreibeSteige schreibt je Bahnsteig (Quay ohne ParentQuayRef) eine Zeile; Kanten (Gleise) und Abschnitte
// darunter gehen als Listen in ihren Bahnsteig. Fehlt am Bahnsteig eine Angabe, gilt die erste seiner Kanten.
func schreibeSteige(k Kontext, aus Ausgabe, s netexStopPlace) error {
	nach := map[string]*netexQuay{}
	for i := range s.Steige {
		nach[s.Steige[i].ID] = &s.Steige[i]
	}
	wurzel := func(q *netexQuay) *netexQuay {
		for i := 0; q.Eltern.Ref != "" && i < len(s.Steige); i++ {
			e, ok := nach[q.Eltern.Ref]
			if !ok {
				break
			}
			q = e
		}
		return q
	}
	type steig struct {
		q                  *netexQuay
		gleise, abschnitte []string
		kanten             []*netexQuay
	}
	var reihe []*steig
	je := map[*netexQuay]*steig{}
	for i := range s.Steige {
		q := &s.Steige[i]
		w := wurzel(q)
		st := je[w]
		if st == nil {
			st = &steig{q: w, gleise: []string{}, abschnitte: []string{}}
			je[w] = st
			reihe = append(reihe, st)
		}
		if q == w {
			continue
		}
		name := strings.TrimSpace(q.Schild)
		if name == "" {
			name = strings.TrimSpace(q.Name)
		}
		if q.Art == "railPlatformSector" {
			st.abschnitte = append(st.abschnitte, name)
		} else {
			st.gleise = append(st.gleise, name)
			st.kanten = append(st.kanten, q)
		}
	}
	for _, st := range reihe {
		q := st.q
		erst := func(f func(*netexQuay) string) string {
			if v := strings.TrimSpace(f(q)); v != "" {
				return v
			}
			for _, x := range st.kanten {
				if v := strings.TrimSpace(f(x)); v != "" {
					return v
				}
			}
			return ""
		}
		hoehe := steigHoehe(erst(func(x *netexQuay) string { return x.Hoehe }))
		laenge := flexZahl32(erst(func(x *netexQuay) string { return x.Laenge }))
		breite := flexZahl32(erst(func(x *netexQuay) string { return x.Breite }))
		z := q.Zugang
		if err := aus.Fuege("netex_steig", k.Quelle, s.ID, q.ID, k.Datensatz.Zeit, strings.TrimSpace(q.Name), q.Art, st.gleise, st.abschnitte,
			hoehe, laenge, breite, q.Lage, q.Licht, z.Stufenfrei, z.Rollstuhl, z.Leitsystem, z.Ansagen, z.Anzeigen, z.EbenerZustieg,
			uint8(min(len(q.Schutz), 1))); err != nil {
			return err
		}
	}
	return nil
}

// steigHoehe liest die Bahnsteighöhe: NeTEx nennt Meter („0.76“), einige Bahnhöfe Zentimeter („55“).
func steigHoehe(s string) *uint16 {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || v <= 0 {
		return nil
	}
	if v < 3 {
		v *= 100
	}
	if v > 200 {
		return nil
	}
	return zeiger(uint16(math.Round(v)))
}

func flexZahl32(s string) *float32 {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || v <= 0 {
		return nil
	}
	return zeiger(float32(v))
}
