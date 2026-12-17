package rekonstruktion

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/oepnvnet/server/internal/datenbank"
	"math"
	"time"
)

// Baustelle ist ein Ereignis der Autobahn-API (Baustelle, Sperrung, Warnung) im Stand eines Zeitpunkts.
type Baustelle struct {
	Dienst, Kennung, Typ    string
	Titel, Untertitel, Text string
	Lat, Lon                float64
	Gesperrt, Kuenftig      bool
	Beginn                  *time.Time
	Geometrie               json.RawMessage // GeoJSON-Linie, wenn die Quelle eine liefert
	Seit                    time.Time       // letzte Änderung bis zum Zeitpunkt
}

// Baustellenfilter wählt Ereignisse aus. Text und Linien kosten viel Platz und kommen nur auf Wunsch.
type Baustellenfilter struct {
	Dienste []string
	T       time.Time
	Rahmen  [4]float64
	Grenze  int
	Kennung string // leer: alle im Rahmen
	Text    bool
	Linien  bool
}

// Baustellenquelle liefert Autobahn-Ereignisse aus der Aufzeichnung. Quellen ohne diese Fähigkeit
// (etwa in Tests) zeigen keine Ebene Baustellen.
type Baustellenquelle interface {
	Baustellen(ctx context.Context, f Baustellenfilter) ([]Baustelle, int, error)
}

var abfrageBaustellen = datenbank.Benenne("baustellen")

// Baustellen liest je Kennung den letzten Stand bis f.T; verschwundene Ereignisse (vorhanden = 0) fallen weg.
func (q CHQuelle) Baustellen(ctx context.Context, f Baustellenfilter) ([]Baustelle, int, error) {
	text, geo := "''", "''"
	if f.Text {
		text = "argMax(beschreibung, abgerufen)"
	}
	if f.Linien {
		geo = "argMax(JSONExtractRaw(daten, 'geometry'), abgerufen)"
	}
	werte := []any{f.Dienste, f.T.UTC()}
	kennung := ""
	if f.Kennung != "" {
		kennung = " AND kennung = ?"
		werte = append(werte, f.Kennung)
	}
	werte = append(werte, f.Rahmen[0], f.Rahmen[2], f.Rahmen[1], f.Rahmen[3])
	rows, err := q.CH.Zeilen(ctx, abfrageBaustellen, `
SELECT dienst, kennung, typ, titel, untertitel, text, lat, lon, gesperrt, kuenftig, beginn, geo, seit FROM (
  SELECT dienst, kennung,
    argMax(vorhanden, abgerufen) AS v, argMax(typ, abgerufen) AS typ, argMax(titel, abgerufen) AS titel,
    argMax(untertitel, abgerufen) AS untertitel, `+text+` AS text,
    argMax(lat, abgerufen) AS lat, argMax(lon, abgerufen) AS lon, argMax(gesperrt, abgerufen) AS gesperrt,
    argMax(kuenftig, abgerufen) AS kuenftig, argMax(beginn, abgerufen) AS beginn,
    `+geo+` AS geo, max(abgerufen) AS seit
  FROM autobahn_ereignis WHERE dienst IN ? AND abgerufen <= ?`+kennung+`
  GROUP BY dienst, kennung)
WHERE v = 1 AND lat IS NOT NULL AND lon IS NOT NULL AND lon BETWEEN ? AND ? AND lat BETWEEN ? AND ?
ORDER BY gesperrt DESC, seit DESC`, werte...)
	if err != nil {
		return nil, 0, fmt.Errorf("Autobahn-Ereignisse lassen sich nicht lesen: %w", err)
	}
	defer rows.Close()
	var liste []Baustelle
	n := 0
	for rows.Next() {
		n++
		if len(liste) >= f.Grenze {
			continue
		}
		var b Baustelle
		var lat, lon *float64
		var gesperrt, kuenftig uint8
		var g string
		if err := rows.Scan(&b.Dienst, &b.Kennung, &b.Typ, &b.Titel, &b.Untertitel, &b.Text, &lat, &lon, &gesperrt, &kuenftig, &b.Beginn, &g, &b.Seit); err != nil {
			return nil, 0, fmt.Errorf("Autobahn-Ereignis ist nicht lesbar: %w", err)
		}
		b.Lat, b.Lon = *lat, *lon
		b.Gesperrt, b.Kuenftig = gesperrt == 1, kuenftig == 1
		b.Geometrie = kuerzeLinie(g)
		liste = append(liste, b)
	}
	return liste, n, rows.Err()
}

// kuerzeLinie prüft eine GeoJSON-Linie und kürzt ihre Koordinaten auf fünf Stellen.
func kuerzeLinie(s string) json.RawMessage {
	if len(s) < 3 {
		return nil
	}
	var g struct {
		Type        string      `json:"type"`
		Coordinates [][]float64 `json:"coordinates"`
	}
	if json.Unmarshal([]byte(s), &g) != nil || g.Type != "LineString" || len(g.Coordinates) < 2 {
		return nil
	}
	for _, p := range g.Coordinates {
		for i := range p {
			p[i] = rundeGrad(p[i])
		}
	}
	b, _ := json.Marshal(g)
	return b
}

// baustellenGeoJSON liefert je Ereignis einen Punkt und, wenn vorhanden, die Linie.
func baustellenGeoJSON(liste []Baustelle, zone *time.Location) map[string]any {
	features := []any{}
	for _, b := range liste {
		p := map[string]any{"id": b.Kennung, "dienst": b.Dienst, "typ": b.Typ, "titel": b.Titel, "untertitel": b.Untertitel,
			"gesperrt": b.Gesperrt, "kuenftig": b.Kuenftig, "seit": b.Seit.In(zone).Format(time.RFC3339)}
		if b.Text != "" {
			p["text"] = b.Text
		}
		if b.Beginn != nil {
			p["beginn"] = b.Beginn.In(zone).Format(time.RFC3339)
		}
		features = append(features, map[string]any{"type": "Feature", "properties": p,
			"geometry": map[string]any{"type": "Point", "coordinates": []float64{rundeGrad(b.Lon), rundeGrad(b.Lat)}}})
		if b.Geometrie != nil {
			features = append(features, map[string]any{"type": "Feature", "properties": map[string]any{"id": b.Kennung, "dienst": b.Dienst, "gesperrt": b.Gesperrt},
				"geometry": b.Geometrie})
		}
	}
	return map[string]any{"type": "FeatureCollection", "features": features}
}

// rundeGrad kürzt Koordinaten auf fünf Stellen (rund ein Meter).
func rundeGrad(v float64) float64 { return math.Round(v*1e5) / 1e5 }
