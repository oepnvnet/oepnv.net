package rekonstruktion

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/oepnvnet/server/internal/sperre"
)

// Der öffentliche Port weist gesperrte Adressen mit 403 und dem Text ab; andere Besucher und der interne Port bleiben offen.
func TestOeffentlicherHandlerSperre(t *testing.T) {
	liste := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v4/") {
			io.WriteString(w, "198.51.100.0/24\n")
			return
		}
		io.WriteString(w, "2001:db8::/32\n")
	}))
	defer liste.Close()
	sp, err := sperre.Neu(sperre.Optionen{Laender: []string{"xx"}, QuelleV4: liste.URL + "/v4/{land}", QuelleV6: liste.URL + "/v6/{land}", Auffrischen: time.Hour, Wiederholen: time.Minute,
		Zeitlimit: 2 * time.Second, MaxBytes: 1 << 20, IPKopf: "X-Besucher", Text: "Aus {land} gesperrt."}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	sp.Aktualisiere(context.Background())
	a := testAuskunft(t)
	mitTestOberflaeche(t, a)
	a.MitSperre(sp)
	srv := httptest.NewServer(a.OeffentlicherHandler())
	defer srv.Close()
	hole := func(pfad, adresse string) (int, string) {
		r, _ := http.NewRequest("GET", srv.URL+pfad, nil)
		if adresse != "" {
			r.Header.Set("X-Besucher", adresse)
		}
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	if st, body := hole("/", "198.51.100.77"); st != 403 || body != "Aus XX gesperrt." {
		t.Fatalf("gesperrte IPv4: %d %q", st, body)
	}
	if st, _ := hole("/karte/konfig", "2001:db8:1::5"); st != 403 {
		t.Fatalf("gesperrte IPv6: %d", st)
	}
	if st, _ := hole("/", "203.0.113.9"); st != 200 {
		t.Fatalf("freie Adresse: %d", st)
	}
	// der interne Handler kennt die Sperre nicht (Health, Metriken)
	in := httptest.NewServer(a.Handler())
	defer in.Close()
	r, _ := http.NewRequest("GET", in.URL+"/metrics", nil)
	r.Header.Set("X-Besucher", "198.51.100.77")
	res, err := http.DefaultClient.Do(r)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("intern: %v %v", err, res)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(b), `fahrtenschreiber_sperre_abgewiesen_total{land="xx"} 2`) {
		t.Fatalf("Zähler fehlt: %s", b)
	}
}
