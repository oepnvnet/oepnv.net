package abfrage

import (
	"context"
	"math"
	"slices"

	"github.com/oepnvnet/server/internal/datenbank"
)

// Strecke in der Sicht „Zahlen“: je Gattung, wie weit ihre Fahrten laut Plan fuhren, dazu die Pünktlichkeit nach Länge
// der Fahrt und nach Lage des Halts in der Fahrt. Die Länge jeder Fahrt rechnet die Auskunft einmal je Fahrplan
// (rekonstruktion.FahrtStrecke: Gleise und Straßen aus OpenStreetMap, sonst Luftlinie); hier kommen nur die Fahrten des
// Tages aus ClickHouse dazu.

// FahrtLaenge ist die geplante Länge einer Fahrt, mit dem Hash ihrer trip_id gefunden.
type FahrtLaenge func(hash uint64) (meter, wegMeter float64, dauerS int32, ok bool)

// MitStrecken gibt den Zahlen die Längen der Fahrten; bereit meldet, ob sie zum aktuellen Fahrplan gerechnet sind.
func (d *Dienst) MitStrecken(bereit func() bool, laenge FahrtLaenge) {
	d.streckeBereit, d.fahrtLaenge = bereit, laenge
}

// ZahlenStrecke ergänzt eine Gattung um ihre Strecke. Kilometer laut Plan; null, wenn keine Fahrt eine Länge hat.
type ZahlenStrecke struct {
	KmGeplant     *float64 `json:"km_geplant"`      // alle Fahrten mit Länge, auch ausgefallene
	KmGefahren    *float64 `json:"km_gefahren"`     // ohne ausgefallene Fahrten; teilweise ausgefallene nach dem Anteil bedienter Halte
	FahrtKmMittel *float64 `json:"fahrt_km_mittel"` // mittlere Länge einer Fahrt
	FahrtKmMedian *float64 `json:"fahrt_km_median"`
	HaltAbstandKm *float64 `json:"halt_abstand_km"` // mittlerer Abstand aufeinanderfolgender Halte: km_geplant / (Halte − Fahrten)
	TempoKmh      *float64 `json:"tempo_kmh"`       // Reisegeschwindigkeit laut Plan: km_geplant / Fahrzeit laut Plan
	// Anteil der Kilometer, die entlang Gleis oder Straße gemessen sind (Prozent); der Rest ist Luftlinie
	KmWegAnteil       *float64 `json:"km_weg_anteil"`
	FahrtenMitStrecke uint64   `json:"fahrten_mit_strecke"` // Fahrten, die der aktuelle Fahrplan kennt
}

// ZahlenLaengenStufe ist die Pünktlichkeit der Fahrten einer Länge (alle Gattungen).
type ZahlenLaengenStufe struct {
	VonKm          float64  `json:"von_km"` // ab dieser Länge
	BisKm          *float64 `json:"bis_km"` // unter dieser Länge; null: offen nach oben
	Fahrten        uint64   `json:"fahrten"`
	Halte          uint64   `json:"halte"`
	MitEchtzeit    uint64   `json:"mit_echtzeit"`
	Puenktlichkeit *float64 `json:"puenktlichkeit"` // wie bei den Gattungen: Halte mit Echtzeit höchstens Toleranz spät
}

// ZahlenDrittel ist die Pünktlichkeit an den Halten eines Drittels der Fahrt (nach Zahl der Halte).
type ZahlenDrittel struct {
	Drittel        string   `json:"drittel"` // anfang, mitte, ende
	MitEchtzeit    uint64   `json:"mit_echtzeit"`
	Puenktlichkeit *float64 `json:"puenktlichkeit"`
	Mittel         *float64 `json:"mittel"` // mittlere Verspätung der gefahrenen Halte mit Echtzeit, Minuten
}

var (
	abfrageZahlenFahrten = datenbank.Benenne("zahlen_fahrten")
	abfrageZahlenDrittel = datenbank.Benenne("zahlen_drittel")
)

// streckeJe sammelt die Fahrten einer Gattung.
type streckeJe struct {
	m, w, gefahren, sekunden float64
	halte, fahrten           uint64
	laengen                  []float64
}

// zahlenStrecken ergänzt z um die Strecke je Gattung, die Pünktlichkeit nach Länge und nach Drittel der Fahrt. Ohne
// Längen (Auskunft noch beim Rechnen) bleiben die Felder null; false: die Antwort nicht zwischenspeichern.
func (d *Dienst) zahlenStrecken(ctx context.Context, z *Zahlen, gattungAusdruck string, par []any) (bool, error) {
	if err := d.zahlenDrittel(ctx, z, par); err != nil {
		return false, err
	}
	if d.fahrtLaenge == nil || d.streckeBereit == nil || !d.streckeBereit() {
		return d.fahrtLaenge == nil, nil
	}
	rows, err := d.l.Zeilen(d.grenzen(ctx), abfrageZahlenFahrten, "SELECT cityHash64(fahrt), toString("+gattungAusdruck+") AS g, count(), countIf(echtzeit = 1),"+
		" countIf(echtzeit = 1 AND status = 'gefahren' AND verspaetung_s <= @toleranz), countIf(status IN ('ausgefallen', 'ausgelassen'))"+
		" FROM ankunft WHERE tag = @tag GROUP BY fahrt, g", par...)
	if err != nil {
		return false, uebersetze(err)
	}
	defer rows.Close()
	je := map[string]*streckeJe{}
	grenzen := make([]float64, len(d.e.ZahlenStreckeStufenKm))
	for i, g := range d.e.ZahlenStreckeStufenKm {
		grenzen[i] = float64(g)
	}
	stufen := make([]ZahlenLaengenStufe, len(grenzen)+1)
	gut := make([]uint64, len(stufen))
	for i := range stufen {
		if i > 0 {
			stufen[i].VonKm = grenzen[i-1]
		}
		if i < len(grenzen) {
			b := grenzen[i]
			stufen[i].BisKm = &b
		}
	}
	for rows.Next() {
		var hash, halte, mit, puenktlich, aus uint64
		var g string
		if err := rows.Scan(&hash, &g, &halte, &mit, &puenktlich, &aus); err != nil {
			return false, uebersetze(err)
		}
		meter, wegM, dauer, ok := d.fahrtLaenge(hash)
		if !ok {
			continue
		}
		s := je[g]
		if s == nil {
			s = &streckeJe{}
			je[g] = s
		}
		km := meter / 1000
		s.m += km
		s.w += wegM / 1000
		s.gefahren += km * float64(halte-min(aus, halte)) / float64(max(halte, 1))
		s.sekunden += float64(max(dauer, 0))
		s.halte += halte
		s.fahrten++
		s.laengen = append(s.laengen, km)
		i, genau := slices.BinarySearch(grenzen, km) // eine Grenze gehört zur Stufe darüber: 5 km zählt zu „5 bis 20“
		if genau {
			i++
		}
		stufen[i].Fahrten++
		stufen[i].Halte += halte
		stufen[i].MitEchtzeit += mit
		gut[i] += puenktlich
	}
	if err := rows.Err(); err != nil {
		return false, uebersetze(err)
	}
	for i := range z.Gattungen {
		x := &z.Gattungen[i]
		s := je[x.Gattung]
		if s == nil || s.fahrten == 0 {
			continue
		}
		slices.Sort(s.laengen)
		x.KmGeplant, x.KmGefahren = rund1(s.m), rund1(s.gefahren)
		x.FahrtKmMittel, x.FahrtKmMedian = rund1(s.m/float64(s.fahrten)), rund1(median(s.laengen))
		if s.halte > s.fahrten {
			x.HaltAbstandKm = rund2(s.m / float64(s.halte-s.fahrten))
		}
		if s.sekunden > 0 {
			x.TempoKmh = rund1(s.m / (s.sekunden / 3600))
		}
		if s.m > 0 {
			x.KmWegAnteil = rund1(100 * s.w / s.m)
		}
		x.FahrtenMitStrecke = s.fahrten
	}
	for i := range stufen {
		if stufen[i].MitEchtzeit > 0 {
			stufen[i].Puenktlichkeit = rund1(100 * float64(gut[i]) / float64(stufen[i].MitEchtzeit))
		}
	}
	z.LaengenStufen = stufen
	return true, nil
}

// zahlenDrittel rechnet die Pünktlichkeit je Drittel der Fahrt: Position des Halts gegen die Zahl der Halte der Fahrt.
func (d *Dienst) zahlenDrittel(ctx context.Context, z *Zahlen, par []any) error {
	rows, err := d.l.Zeilen(d.grenzen(ctx), abfrageZahlenDrittel, "SELECT multiIf(pos * 3 < n, 0, pos * 3 < 2 * n, 1, 2) AS k, countIf(echtzeit = 1),"+
		" countIf(echtzeit = 1 AND status = 'gefahren' AND verspaetung_s <= @toleranz), avgIf(verspaetung_s, echtzeit = 1 AND status = 'gefahren') / 60"+
		" FROM (SELECT pos, echtzeit, status, verspaetung_s, max(pos) OVER (PARTITION BY fahrt) + 1 AS n FROM ankunft WHERE tag = @tag)"+
		" GROUP BY k ORDER BY k", par...)
	if err != nil {
		return uebersetze(err)
	}
	defer rows.Close()
	namen := []string{"anfang", "mitte", "ende"}
	z.Drittel = []ZahlenDrittel{}
	for rows.Next() {
		var k uint8
		var mit, gut uint64
		var mittel float64
		if err := rows.Scan(&k, &mit, &gut, &mittel); err != nil {
			return uebersetze(err)
		}
		x := ZahlenDrittel{Drittel: namen[min(int(k), 2)], MitEchtzeit: mit}
		if mit > 0 {
			x.Puenktlichkeit = rund1(100 * float64(gut) / float64(mit))
		}
		if !math.IsNaN(mittel) && !math.IsInf(mittel, 0) {
			x.Mittel = rund1(mittel)
		}
		z.Drittel = append(z.Drittel, x)
	}
	return rows.Err()
}

func median(sortiert []float64) float64 {
	n := len(sortiert)
	if n%2 == 1 {
		return sortiert[n/2]
	}
	return (sortiert[n/2-1] + sortiert[n/2]) / 2
}

func rund2(x float64) *float64 {
	r := math.Round(x*100) / 100
	return &r
}
