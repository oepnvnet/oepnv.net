package rekonstruktion

import (
	"fmt"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/oepnvnet/server/internal/frische"
)

// FaktenNeuAntwort bestätigt einen Auftrag „fakten-neu“.
type FaktenNeuAntwort struct {
	Tage []string `json:"tage"`
}

// FaktenNeuRoute liefert POST /fakten/neu?von=JJJJ-MM-TT&bis=JJJJ-MM-TT für den internen Port. Die Tage werden
// vorgemerkt; die nächste Runde des Faktenschreibers löscht und schreibt sie neu. z zeigt auf den Faktenschreiber,
// sobald er läuft; maxTage ist editor.neu_schreiben_max_tage.
func FaktenNeuRoute(z *atomic.Pointer[Faktenschreiber], maxTage int) func(*frische.Mux) {
	return func(mux *frische.Mux) {
		mux.HandleFunc("POST /fakten/neu", frische.Nie, func(w http.ResponseWriter, r *http.Request) {
			fs := z.Load()
			if fs == nil {
				schreibeJSON(w, http.StatusServiceUnavailable, fehlerAntwort{"Der Faktenschreiber startet noch (Gemeindegrenzen laden). Später erneut versuchen; Log der Auskunft: „Gemeinden geladen“.", "nicht_bereit"})
				return
			}
			q := r.URL.Query()
			von, err := time.Parse(time.DateOnly, q.Get("von"))
			if err != nil {
				schreibeJSON(w, http.StatusBadRequest, fehlerAntwort{fmt.Sprintf("von = %q ist kein Tag. Form JJJJ-MM-TT angeben, etwa 2026-10-06.", q.Get("von")), "eingabe"})
				return
			}
			bis := von
			if q.Get("bis") != "" {
				if bis, err = time.Parse(time.DateOnly, q.Get("bis")); err != nil || bis.Before(von) {
					schreibeJSON(w, http.StatusBadRequest, fehlerAntwort{fmt.Sprintf("bis = %q ist kein Tag ab %s. Form JJJJ-MM-TT angeben.", q.Get("bis"), von.Format(time.DateOnly)), "eingabe"})
					return
				}
			}
			var tage []Datum
			for d := DatumAus(von); d <= DatumAus(bis); d++ {
				tage = append(tage, d)
			}
			if len(tage) > maxTage {
				schreibeJSON(w, http.StatusBadRequest, fehlerAntwort{fmt.Sprintf("%d Tage auf einmal sind zu viele, höchstens %d (editor.neu_schreiben_max_tage). Den Zeitraum aufteilen.", len(tage), maxTage), "eingabe"})
				return
			}
			if err := fs.SchreibeNeu(tage...); err != nil {
				schreibeJSON(w, http.StatusBadRequest, fehlerAntwort{err.Error(), "eingabe"})
				return
			}
			a := FaktenNeuAntwort{}
			for _, t := range tage {
				a.Tage = append(a.Tage, t.String())
			}
			schreibeJSON(w, http.StatusAccepted, a)
		})
	}
}
