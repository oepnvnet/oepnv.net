package verarbeitung

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/oepnvnet/server/internal/rohspeicher"
)

// GBFS liest Sharing-Feeds (GBFS 1.x bis 3.x). Fahrzeuge und Stationsstatus landen als Änderungen in
// gbfs_fahrzeug und gbfs_station_status, Stationsstammdaten in gbfs_station, alle übrigen Feeds,
// die Discovery-Dateien und der Katalog als Dokument. Zeitstempel, die sich bei jedem Abruf ändern
// (last_reported, last_updated), zählen nicht als Änderung; die Rohdaten behalten sie.
type GBFS struct {
	mu  sync.Mutex
	b   bestand
	dok *Dokument
}

func NeuGBFS() *GBFS { return &GBFS{b: bestand{}, dok: NeuDokument()} }

type gbfsHuelle struct {
	LastUpdated json.RawMessage `json:"last_updated"`
	Data        json.RawMessage `json:"data"`
}

// gbfsFeed zerlegt die Feed-Adresse in System (Adresse ohne letzten Pfadteil) und Feedname.
// Ströme mit Vorsatz (index:, gbfs:) sind Katalog und Discovery-Dateien und haben keinen Feednamen.
func gbfsFeed(strom string) (system, feed string) {
	if !strings.HasPrefix(strom, "http") {
		return "", ""
	}
	u := strom
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		u = u[:i]
	}
	i := strings.LastIndex(u, "/")
	return u[:i], strings.TrimSuffix(u[i+1:], ".json")
}

func (p *GBFS) Verarbeite(k Kontext, aus Ausgabe) error {
	d := k.Datensatz
	if d.Art != rohspeicher.ArtAntwort || len(d.Inhalt) == 0 {
		return nil
	}
	system, feed := gbfsFeed(d.Strom)
	var h gbfsHuelle
	if err := json.Unmarshal(d.Inhalt, &h); err != nil {
		if feed == "" {
			return p.dok.Verarbeite(k, aus) // Katalog (CSV)
		}
		return fmt.Errorf("GBFS-Feed %s ist kein lesbares JSON: %w", d.Strom, err)
	}
	feedZeit := flexZeit(h.LastUpdated, k.Zone)

	p.mu.Lock()
	defer p.mu.Unlock()
	switch feed {
	case "vehicle_status", "free_bike_status":
		return p.fahrzeuge(k, aus, system, feedZeit, h.Data)
	case "station_status":
		return p.stationStatus(k, aus, system, feedZeit, h.Data)
	case "station_information":
		return p.stationen(k, aus, system, h.Data)
	}
	return p.dok.schreibe(k, aus, fingerabdruck(h.Data))
}

type gbfsFahrzeug struct {
	VehicleID          string          `json:"vehicle_id"`
	BikeID             string          `json:"bike_id"`
	Lat                json.RawMessage `json:"lat"`
	Lon                json.RawMessage `json:"lon"`
	IsReserved         json.RawMessage `json:"is_reserved"`
	IsDisabled         json.RawMessage `json:"is_disabled"`
	VehicleTypeID      string          `json:"vehicle_type_id"`
	CurrentRangeMeters json.RawMessage `json:"current_range_meters"`
	CurrentFuelPercent json.RawMessage `json:"current_fuel_percent"`
	StationID          string          `json:"station_id"`
	LastReported       json.RawMessage `json:"last_reported"`
}

func (p *GBFS) fahrzeuge(k Kontext, aus Ausgabe, system string, feedZeit *time.Time, data json.RawMessage) error {
	var liste struct {
		Vehicles []gbfsFahrzeug `json:"vehicles"`
		Bikes    []gbfsFahrzeug `json:"bikes"`
	}
	if err := json.Unmarshal(data, &liste); err != nil {
		return fmt.Errorf("GBFS-Fahrzeugliste in %s ist nicht lesbar: %w", k.Datensatz.Strom, err)
	}
	d := k.Datensatz
	r := p.b.runde(k.Quelle + "|" + d.Strom)
	for _, f := range append(liste.Vehicles, liste.Bikes...) {
		id := f.VehicleID
		if id == "" {
			id = f.BikeID
		}
		if id == "" {
			continue
		}
		lat, lon := flexZahl(f.Lat), flexZahl(f.Lon)
		reserviert, defekt := flexBool(f.IsReserved), flexBool(f.IsDisabled)
		reichweite, ladestand := flexFloat32(f.CurrentRangeMeters), flexFloat32(f.CurrentFuelPercent)
		if !r.geaendert(id, fingerabdruck(lat, lon, reserviert, defekt, f.VehicleTypeID, reichweite, ladestand, f.StationID)) {
			continue
		}
		if err := aus.Fuege("gbfs_fahrzeug", k.Quelle, system, id, d.Zeit, feedZeit, uint8(1), lat, lon, reserviert, defekt,
			f.VehicleTypeID, reichweite, ladestand, f.StationID, flexZeit(f.LastReported, k.Zone)); err != nil {
			return err
		}
	}
	for _, id := range r.ende() {
		if err := aus.Fuege("gbfs_fahrzeug", k.Quelle, system, id, d.Zeit, feedZeit, uint8(0), (*float64)(nil), (*float64)(nil),
			uint8(0), uint8(0), "", (*float32)(nil), (*float32)(nil), "", (*time.Time)(nil)); err != nil {
			return err
		}
	}
	return nil
}

type gbfsStationStatus struct {
	StationID             string          `json:"station_id"`
	NumVehicles           json.RawMessage `json:"num_vehicles_available"`
	NumBikes              json.RawMessage `json:"num_bikes_available"`
	NumDocks              json.RawMessage `json:"num_docks_available"`
	IsInstalled           json.RawMessage `json:"is_installed"`
	IsRenting             json.RawMessage `json:"is_renting"`
	IsReturning           json.RawMessage `json:"is_returning"`
	VehicleTypesAvailable json.RawMessage `json:"vehicle_types_available"`
	LastReported          json.RawMessage `json:"last_reported"`
}

func (p *GBFS) stationStatus(k Kontext, aus Ausgabe, system string, feedZeit *time.Time, data json.RawMessage) error {
	var liste struct {
		Stations []gbfsStationStatus `json:"stations"`
	}
	if err := json.Unmarshal(data, &liste); err != nil {
		return fmt.Errorf("GBFS-Stationsstatus in %s ist nicht lesbar: %w", k.Datensatz.Strom, err)
	}
	d := k.Datensatz
	r := p.b.runde(k.Quelle + "|" + d.Strom)
	for _, s := range liste.Stations {
		if s.StationID == "" {
			continue
		}
		fahrzeuge := flexUint32(s.NumVehicles)
		if fahrzeuge == nil {
			fahrzeuge = flexUint32(s.NumBikes)
		}
		plaetze := flexUint32(s.NumDocks)
		installiert, ausleihe, rueckgabe := flexBool(s.IsInstalled), flexBool(s.IsRenting), flexBool(s.IsReturning)
		jeTyp := string(s.VehicleTypesAvailable)
		if !r.geaendert(s.StationID, fingerabdruck(fahrzeuge, plaetze, installiert, ausleihe, rueckgabe, jeTyp)) {
			continue
		}
		if err := aus.Fuege("gbfs_station_status", k.Quelle, system, s.StationID, d.Zeit, feedZeit, uint8(1), fahrzeuge, plaetze,
			installiert, ausleihe, rueckgabe, jeTyp, flexZeit(s.LastReported, k.Zone)); err != nil {
			return err
		}
	}
	for _, id := range r.ende() {
		if err := aus.Fuege("gbfs_station_status", k.Quelle, system, id, d.Zeit, feedZeit, uint8(0), (*uint32)(nil), (*uint32)(nil),
			uint8(0), uint8(0), uint8(0), "", (*time.Time)(nil)); err != nil {
			return err
		}
	}
	return nil
}

type gbfsStation struct {
	StationID string          `json:"station_id"`
	Name      json.RawMessage `json:"name"`
	Lat       json.RawMessage `json:"lat"`
	Lon       json.RawMessage `json:"lon"`
	Capacity  json.RawMessage `json:"capacity"`
}

// gbfsText liest einen Namen als Text (GBFS 2) oder als Liste von Übersetzungen (GBFS 3, Deutsch bevorzugt).
func gbfsText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var l []struct{ Text, Language string }
	if json.Unmarshal(raw, &l) != nil || len(l) == 0 {
		return ""
	}
	for _, t := range l {
		if strings.HasPrefix(t.Language, "de") {
			return t.Text
		}
	}
	return l[0].Text
}

func (p *GBFS) stationen(k Kontext, aus Ausgabe, system string, data json.RawMessage) error {
	var liste struct {
		Stations []json.RawMessage `json:"stations"`
	}
	if err := json.Unmarshal(data, &liste); err != nil {
		return fmt.Errorf("GBFS-Stationsliste in %s ist nicht lesbar: %w", k.Datensatz.Strom, err)
	}
	d := k.Datensatz
	r := p.b.runde(k.Quelle + "|" + d.Strom)
	for _, roh := range liste.Stations {
		var s gbfsStation
		if json.Unmarshal(roh, &s) != nil || s.StationID == "" {
			continue
		}
		if !r.geaendert(s.StationID, fingerabdruck(roh)) {
			continue
		}
		if err := aus.Fuege("gbfs_station", k.Quelle, system, s.StationID, d.Zeit, uint8(1), gbfsText(s.Name),
			flexZahl(s.Lat), flexZahl(s.Lon), flexUint32(s.Capacity), string(roh)); err != nil {
			return err
		}
	}
	for _, id := range r.ende() {
		if err := aus.Fuege("gbfs_station", k.Quelle, system, id, d.Zeit, uint8(0), "", (*float64)(nil), (*float64)(nil), (*uint32)(nil), ""); err != nil {
			return err
		}
	}
	return nil
}
