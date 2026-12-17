package quellen

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/oepnvnet/server/internal/abruf"
	"github.com/oepnvnet/server/internal/einstellungen"
)

// irisZone ist die Zeitzone, in der die IRIS-API Datum und Stunde des Plans erwartet.
var irisZone = func() *time.Location {
	l, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		panic(err)
	}
	return l
}()

// IRIS rotiert über die Bahnhöfe: je Takt pro_takt Bahnhöfe mit fchg, dazu einmal je Bahnhof und Stunde der Plan.
type IRIS struct {
	e         einstellungen.Quelle
	h         Holer
	bahnhoefe []string
	geladenAm time.Time
	pos       int
	planTag   string
	geholt    map[string]bool
}

func NeuIRIS(e einstellungen.Quelle, h Holer) *IRIS {
	return &IRIS{e: e, h: h, geholt: map[string]bool{}}
}

func (q *IRIS) Anfragen(ctx context.Context, jetzt time.Time) ([]abruf.Anfrage, error) {
	if err := q.ladeBahnhoefe(ctx, jetzt); err != nil {
		return nil, err
	}
	if len(q.bahnhoefe) == 0 {
		return nil, fmt.Errorf("IRIS: Bahnhofsliste ist leer. quellen.iris.bahnhofsliste prüfen oder den StaDa-Abruf (stada_url, Zugang) kontrollieren.")
	}
	q.raeumePlanAuf(jetzt)
	var a []abruf.Anfrage
	for i := 0; i < q.e.ProTakt; i++ {
		eva := q.bahnhoefe[q.pos%len(q.bahnhoefe)]
		q.pos = (q.pos + 1) % len(q.bahnhoefe)
		a = append(a, abruf.Anfrage{Strom: "fchg/" + eva, URL: q.e.BasisURL + "/fchg/" + eva, Zugang: q.e.Zugang})
		for h := 0; h <= q.e.PlanVorlaufStunden; h++ {
			t := jetzt.In(irisZone).Add(time.Duration(h) * time.Hour)
			schluessel := eva + "/" + t.Format("060102") + "/" + t.Format("15")
			if q.geholt[schluessel] {
				continue
			}
			q.geholt[schluessel] = true
			a = append(a, abruf.Anfrage{Strom: "plan/" + schluessel, URL: q.e.BasisURL + "/plan/" + schluessel, Zugang: q.e.Zugang})
		}
	}
	return a, nil
}

// raeumePlanAuf vergisst bei Tageswechsel die Pläne vergangener Tage.
func (q *IRIS) raeumePlanAuf(jetzt time.Time) {
	heute := jetzt.In(irisZone).Format("060102")
	if heute == q.planTag {
		return
	}
	q.planTag = heute
	for k := range q.geholt {
		if teile := strings.Split(k, "/"); len(teile) == 3 && teile[1] < heute {
			delete(q.geholt, k)
		}
	}
}

func (q *IRIS) ladeBahnhoefe(ctx context.Context, jetzt time.Time) error {
	if q.bahnhoefe != nil && jetzt.Sub(q.geladenAm) < q.e.BahnhofslisteAbstand.D() {
		return nil
	}
	var liste []string
	mitStada, mitIRIS := false, false
	for _, x := range q.e.Bahnhofsliste {
		switch x {
		case "stada":
			mitStada = true
		case "iris":
			mitIRIS = true
		default:
			liste = append(liste, x)
		}
	}
	if mitIRIS {
		erg, err := q.h.Hole(ctx, abruf.Anfrage{Strom: "iris-stationen", URL: q.e.BasisURL + "/station/*", Zugang: q.e.Zugang, Unbedingt: q.bahnhoefe == nil})
		if err == nil && erg.Unveraendert && q.bahnhoefe != nil {
			q.geladenAm = jetzt
			return nil
		}
		if err != nil {
			if q.bahnhoefe != nil {
				q.geladenAm = jetzt
				return nil
			}
			return fmt.Errorf("IRIS: Stationsliste lässt sich nicht laden: %w", err)
		}
		liste = append(liste, LeseIRISStationen(erg.Inhalt, q.e.Bahnhofsfilter == "db")...)
	}
	if mitStada {
		erg, err := q.h.Hole(ctx, abruf.Anfrage{Strom: "iris-bahnhofsliste", URL: q.e.StadaURL, Zugang: q.e.Zugang, Unbedingt: q.bahnhoefe == nil})
		if err == nil && erg.Unveraendert && q.bahnhoefe != nil {
			q.geladenAm = jetzt
			return nil
		}
		var eva []string
		if err == nil {
			eva, err = LeseStada(erg.Inhalt)
		}
		if err != nil {
			if q.bahnhoefe != nil {
				q.geladenAm = jetzt // bisherige Liste weiter nutzen, nächster Versuch nach dem Abstand
				return nil
			}
			return fmt.Errorf("IRIS: Bahnhofsliste aus StaDa lässt sich nicht laden: %w", err)
		}
		liste = append(liste, eva...)
	}
	slices.Sort(liste)
	q.bahnhoefe = slices.Compact(liste)
	q.geladenAm = jetzt
	if q.pos >= len(q.bahnhoefe) {
		q.pos = 0
	}
	return nil
}

var (
	irisStation = regexp.MustCompile(`<station\b[^>]*>`)
	irisEVA     = regexp.MustCompile(`\beva="([0-9]+)"`)
	irisDB      = regexp.MustCompile(`\bdb="true"`)
)

// LeseIRISStationen liefert die EVA-Nummern der IRIS-Stationsliste (station/*), auf Wunsch nur
// Stationen mit db="true".
func LeseIRISStationen(b []byte, nurDB bool) []string {
	var eva []string
	for _, st := range irisStation.FindAll(b, -1) {
		if nurDB && !irisDB.Match(st) {
			continue
		}
		if m := irisEVA.FindSubmatch(st); m != nil {
			eva = append(eva, string(m[1]))
		}
	}
	return eva
}
