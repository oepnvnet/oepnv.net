package abfrage

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strconv"
	"time"
)

// Prüfung eines Teilen-Links: Der Zustand im Pfad ist fremde Eingabe. Weiter gehen nur Tage, Toleranz und gültige
// Filter; unbekannte Felder und ungültige Filter fallen weg. Das Ziel der Weiterleitung entsteht nur aus diesen
// geprüften Werten.

// shareKey ist die Form von Dimensionen.
var shareKey = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// shareOperators sind die Vergleiche der Filter (siehe sql.go).
var shareOperators = map[string]bool{"ist": true, "ist_nicht": true}

// shareState ist der geprüfte Zustand eines Teilen-Links; leere Tage und Toleranz 0 heißen: nicht angegeben.
type shareState struct {
	Von, Bis string
	Tol      int
	Filter   []Filter
}

// cleanShareState liest Tage (v, b), Toleranz (t) und Filter (f) und verwirft alles, was nicht die erwartete Form hat.
func cleanShareState(raw map[string]json.RawMessage) shareState {
	var s shareState
	for name, ziel := range map[string]*string{"v": &s.Von, "b": &s.Bis} {
		var tag string
		if json.Unmarshal(raw[name], &tag) == nil {
			if _, err := time.Parse(time.DateOnly, tag); err == nil {
				*ziel = tag
			}
		}
	}
	var tol int
	if json.Unmarshal(raw["t"], &tol) == nil && tol >= 0 {
		s.Tol = tol
	}
	s.Filter = cleanShareFilters(raw["f"])
	return s
}

// cleanShareFilters behält gültige Filter: bekannter Operator, Dimension als Schlüssel, mindestens ein Wert, jeder
// Wert ein Text oder eine Zahl. Zahlen werden zu Text.
func cleanShareFilters(raw json.RawMessage) []Filter {
	var list []json.RawMessage
	query := []Filter{}
	if json.Unmarshal(raw, &list) != nil {
		return query
	}
	for _, item := range list {
		var f struct {
			Dimension string            `json:"dimension"`
			Operator  string            `json:"operator"`
			Werte     []json.RawMessage `json:"werte"`
		}
		if json.Unmarshal(item, &f) != nil || !shareKey.MatchString(f.Dimension) || !shareOperators[f.Operator] || len(f.Werte) == 0 {
			continue
		}
		texts, ok := []string{}, true
		for _, w := range f.Werte {
			var text string
			var number float64
			switch {
			case json.Unmarshal(w, &text) == nil:
				texts = append(texts, text)
			case json.Unmarshal(w, &number) == nil:
				texts = append(texts, strconv.FormatFloat(number, 'f', -1, 64))
			default:
				ok = false
			}
		}
		if !ok {
			continue
		}
		query = append(query, Filter{Dimension: f.Dimension, Operator: f.Operator, Werte: texts})
	}
	return query
}

// shareTarget ist die Seite der Oberfläche, in die ein Teilen-Link führt: ein einzelner Bahnhof oder eine einzelne
// Gemeinde als einziger Filter zu /ort/<Name>, alles andere auf die Startseite. Ein einzelner Tag kommt als ?tag= mit.
func shareTarget(s shareState) string {
	ziel := "/"
	if len(s.Filter) == 1 {
		f := s.Filter[0]
		if (f.Dimension == "bahnhof" || f.Dimension == "gemeinde") && f.Operator == "ist" && len(f.Werte) == 1 && f.Werte[0] != "" {
			ziel = "/ort/" + url.PathEscape(f.Werte[0])
		}
	}
	if s.Von != "" && (s.Bis == "" || s.Bis == s.Von) {
		ziel += "?" + url.Values{"tag": {s.Von}}.Encode()
	}
	return ziel
}
