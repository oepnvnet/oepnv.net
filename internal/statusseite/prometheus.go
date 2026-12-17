package statusseite

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Prometheus fragt die HTTP-Schnittstelle von Prometheus (nur /api/v1/query und /api/v1/query_range).
type Prometheus struct {
	Adresse string // etwa http://oepnv-prometheus:9090
	Client  *http.Client
}

// Reihe ist eine Zeitreihe einer Antwort: ihre Labels und Werte je Zeitpunkt (Unix-Sekunden).
type Reihe struct {
	Labels map[string]string
	Werte  map[int64]float64
}

type antwort struct {
	Status string `json:"status"`
	Error  string `json:"error"`
	Data   struct {
		ResultType string `json:"resultType"`
		Result     []struct {
			Metric map[string]string `json:"metric"`
			Value  []any             `json:"value"`
			Values [][]any           `json:"values"`
		} `json:"result"`
	} `json:"data"`
}

// Jetzt wertet ausdruck zum Zeitpunkt t aus.
func (p *Prometheus) Jetzt(ctx context.Context, ausdruck string, t time.Time) ([]Reihe, error) {
	q := url.Values{"query": {ausdruck}, "time": {strconv.FormatInt(t.Unix(), 10)}}
	return p.frage(ctx, "/api/v1/query", q)
}

// Bereich wertet ausdruck von von bis bis im Abstand schritt aus.
func (p *Prometheus) Bereich(ctx context.Context, ausdruck string, von, bis time.Time, schritt time.Duration) ([]Reihe, error) {
	q := url.Values{
		"query": {ausdruck},
		"start": {strconv.FormatInt(von.Unix(), 10)},
		"end":   {strconv.FormatInt(bis.Unix(), 10)},
		"step":  {strconv.FormatInt(int64(schritt/time.Second), 10)},
	}
	return p.frage(ctx, "/api/v1/query_range", q)
}

func (p *Prometheus) frage(ctx context.Context, pfad string, q url.Values) ([]Reihe, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.Adresse+pfad, nil)
	if err != nil {
		return nil, err
	}
	req.URL.RawQuery = q.Encode()
	c := p.Client
	if c == nil {
		c = http.DefaultClient
	}
	res, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	// Antworten sind klein (eine Reihe je Quelle); mehr als 32 MiB wäre ein Fehler im Ausdruck
	inhalt, err := io.ReadAll(io.LimitReader(res.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	var a antwort
	if err := json.Unmarshal(inhalt, &a); err != nil {
		return nil, fmt.Errorf("Prometheus antwortet mit %s, kein JSON", res.Status)
	}
	if a.Status != "success" {
		return nil, fmt.Errorf("Prometheus: %s", a.Error)
	}
	reihen := make([]Reihe, 0, len(a.Data.Result))
	for _, r := range a.Data.Result {
		w := map[int64]float64{}
		if len(r.Value) == 2 {
			if t, v, ok := punkt(r.Value); ok {
				w[t] = v
			}
		}
		for _, p := range r.Values {
			if t, v, ok := punkt(p); ok {
				w[t] = v
			}
		}
		reihen = append(reihen, Reihe{Labels: r.Metric, Werte: w})
	}
	return reihen, nil
}

// punkt liest [Zeit, "Wert"]; NaN und Unendlich gelten als fehlend.
func punkt(p []any) (int64, float64, bool) {
	if len(p) != 2 {
		return 0, 0, false
	}
	t, ok := p[0].(float64)
	s, ok2 := p[1].(string)
	if !ok || !ok2 {
		return 0, 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, 0, false
	}
	return int64(math.Round(t)), v, true
}
