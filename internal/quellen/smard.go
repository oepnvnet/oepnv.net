package quellen

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/oepnvnet/server/internal/abruf"
	"github.com/oepnvnet/server/internal/einstellungen"
)

// SMARD ruft Zeitreihen der Strommarktdaten der Bundesnetzagentur ab: je Filter (Kennzahl wie 410 für die Netzlast)
// ein Verzeichnis der Wochen (index_hour.json, nicht gespeichert) und je Woche eine Datei. Ein Takt holt die letzten
// zwei Wochen jedes Filters, der Nachtrag alle Wochen ab dem ersten Tag. basis_url endet auf /chart_data/,
// zeitreihen nennt die Filter, bahnhofsliste nicht; die Region ist DE.
type SMARD struct {
	e einstellungen.Quelle
	h Holer
}

func NeuSMARD(e einstellungen.Quelle, h Holer) *SMARD { return &SMARD{e: e, h: h} }

func (q *SMARD) Anfragen(ctx context.Context, jetzt time.Time) ([]abruf.Anfrage, error) {
	return q.plane(ctx, func(w []int64) []int64 { return w[max(len(w)-2, 0):] })
}

func (q *SMARD) NachtragAnfragen(ctx context.Context, von, bis, _ time.Time) ([]abruf.Anfrage, error) {
	return q.plane(ctx, func(w []int64) []int64 {
		var aus []int64
		for _, t := range w {
			// eine Woche reicht bis sieben Tage nach ihrem Beginn
			if time.UnixMilli(t).AddDate(0, 0, 7).After(von) && !time.UnixMilli(t).After(bis.AddDate(0, 0, 1)) {
				aus = append(aus, t)
			}
		}
		return aus
	})
}

func (q *SMARD) plane(ctx context.Context, waehle func([]int64) []int64) ([]abruf.Anfrage, error) {
	var a []abruf.Anfrage
	for _, f := range q.e.Zeitreihen {
		index := q.e.BasisURL + f + "/DE/index_hour.json"
		erg, err := q.h.Hole(ctx, abruf.Anfrage{Strom: "index:" + index, URL: index, Zugang: q.e.Zugang, Unbedingt: true})
		if err != nil {
			return nil, fmt.Errorf("Verzeichnis der Wochen von SMARD (%s) lässt sich nicht laden: %w", index, err)
		}
		var v struct {
			Wochen []int64 `json:"timestamps"`
		}
		if err := json.Unmarshal(erg.Inhalt, &v); err != nil || len(v.Wochen) == 0 {
			return nil, fmt.Errorf("Verzeichnis %s nennt keine Wochen", index)
		}
		for _, t := range waehle(v.Wochen) {
			u := q.e.BasisURL + f + "/DE/" + f + "_DE_hour_" + strconv.FormatInt(t, 10) + ".json"
			a = append(a, abruf.Anfrage{Strom: u, URL: u, Zugang: q.e.Zugang})
		}
	}
	return a, nil
}

// SMARDFilter liest Filter und Wochenbeginn aus der Adresse einer Wochendatei (…/<filter>/DE/<filter>_DE_hour_<ms>.json).
func SMARDFilter(adresse string) (string, bool) {
	teile := strings.Split(adresse, "/")
	if len(teile) < 3 || !strings.HasSuffix(teile[len(teile)-1], ".json") || teile[len(teile)-2] != "DE" {
		return "", false
	}
	return teile[len(teile)-3], true
}
