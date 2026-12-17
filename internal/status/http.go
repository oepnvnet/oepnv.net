package status

import (
	"encoding/json"
	"html/template"
	"net/http"
	"net/http/pprof"
	"sort"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

func fmtZeit(t time.Time) string {
	if t.IsZero() {
		return "–"
	}
	return t.Format("02.01.2006 15:04:05")
}

func fmtMB(b int64) string { return strconv.FormatFloat(float64(b)/(1<<20), 'f', 1, 64) + " MB" }

var seite = template.Must(template.New("status").Funcs(template.FuncMap{"zeit": fmtZeit, "mb": fmtMB}).Parse(`<!doctype html>
<html lang="de"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>fahrtenschreiber · Status</title>
<style>body{font-family:system-ui,sans-serif;margin:16px}table{border-collapse:collapse;width:100%}td,th{border-bottom:1px solid #ccc;padding:4px 8px;text-align:left}.schlecht{color:#b00020}</style>
</head><body>
<h1>fahrtenschreiber</h1>
{{if .Gesund}}<p>Alle Quellen laufen.</p>{{else}}<p class="schlecht">Probleme:</p><ul>{{range .Probleme}}<li class="schlecht">{{.}}</li>{{end}}</ul>{{end}}
<table><thead><tr><th>Quelle</th><th>Letzter Erfolg (UTC)</th><th>Abrufe</th><th>Fehler</th><th>Roh</th><th>Gespeichert</th><th>Lücke</th><th>Restbudget</th><th>Letzter Fehler</th></tr></thead><tbody>
{{range .Zeilen}}<tr><td>{{.Name}}</td><td>{{zeit .Q.LetzterErfolg}}</td><td>{{.Q.Abrufe}}</td><td>{{.Q.Fehler}}</td><td>{{mb .Q.BytesRoh}}</td><td>{{mb .Q.BytesGespeichert}}</td><td>{{if .Q.LueckeOffen}}<span class="schlecht">seit {{zeit .Q.LueckeSeit}}</span>{{else}}–{{end}}</td><td>{{if lt .Q.Restbudget 0}}–{{else}}{{.Q.Restbudget}}{{end}}</td><td>{{.Q.LetzterFehler}}</td></tr>
{{end}}</tbody></table>
</body></html>`))

type zeile struct {
	Name string
	Q    QuellenZustand
}

// Handler liefert /health (JSON, 200 oder 503), /metrics (Prometheus) und / (Statusseite), mit profil auch
// /debug/pprof/ (CPU, Speicher, Goroutinen).
func Handler(z *Zustand, faktor int, jetzt func() time.Time, g prometheus.Gatherer, profil bool) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		ok, probleme := z.Gesund(jetzt(), faktor)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if !ok {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		json.NewEncoder(w).Encode(map[string]any{"gesund": ok, "probleme": probleme})
	})
	mux.Handle("GET /metrics", promhttp.HandlerFor(g, promhttp.HandlerOpts{}))
	if profil {
		mux.HandleFunc("GET /debug/pprof/", pprof.Index)
		mux.HandleFunc("GET /debug/pprof/profile", pprof.Profile)
	}
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		ok, probleme := z.Gesund(jetzt(), faktor)
		k := z.Kopie()
		zeilen := make([]zeile, 0, len(k))
		for n, q := range k {
			zeilen = append(zeilen, zeile{Name: n, Q: q})
		}
		sort.Slice(zeilen, func(i, j int) bool { return zeilen[i].Name < zeilen[j].Name })
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		seite.Execute(w, map[string]any{"Gesund": ok, "Probleme": probleme, "Zeilen": zeilen})
	})
	return mux
}
