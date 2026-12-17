package oberflaeche

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Der Eingang von next.oepnv.net (deploy/next/Caddyfile) reicht die Wege in @daten an die Auskunft weiter, alles
// andere bekommt die Oberfläche aus dem eigenen Ordner. Ginge eine Seite an die Auskunft, käme deren index.html mit
// den Dateien eines anderen Stands der Oberfläche, die next nicht hat: eine weiße Seite (/erkunden, 17.12.2026).
func TestNextGibtJedeSeiteAusDemEigenenOrdner(t *testing.T) {
	inhalt, err := os.ReadFile(filepath.Join("..", "..", "deploy", "next", "Caddyfile"))
	if err != nil {
		t.Fatal(err)
	}
	zeile := regexp.MustCompile(`(?m)^\s*@daten path (.+)$`).FindSubmatch(inhalt)
	if zeile == nil {
		t.Fatal("deploy/next/Caddyfile hat keine Zeile @daten path …")
	}
	muster := strings.Fields(string(zeile[1]))
	trifft := func(pfad string) string {
		for _, m := range muster {
			if m == pfad || (strings.HasSuffix(m, "*") && strings.HasPrefix(pfad, strings.TrimSuffix(m, "*"))) {
				return m
			}
		}
		return ""
	}
	for _, s := range Seiten {
		pfad := strings.TrimSuffix(strings.TrimPrefix(s, "GET "), "{$}")
		pfad = regexp.MustCompile(`\{[a-z]+\}`).ReplaceAllString(pfad, "Beispiel")
		if m := trifft(pfad); m != "" {
			t.Errorf("Die Seite %s geht in deploy/next/Caddyfile über %q an die Auskunft statt an die Oberfläche.", pfad, m)
		}
	}
	// Die Schnittstellen daneben gehen weiter an die Auskunft
	for _, pfad := range []string{"/erkunden/verzeichnis", "/karte/konfig", "/start/live", "/muster/zahlen", "/reise/zeiten", "/vorschau.png"} {
		if trifft(pfad) == "" {
			t.Errorf("%s geht in deploy/next/Caddyfile nicht mehr an die Auskunft.", pfad)
		}
	}
}

// Der Kartengrund der Seite /karte (deploy/karte) liegt als PMTiles-Datei auf der VM; next liefert ihn selbst aus dem
// eingebundenen Ordner, mit Range-Anfragen und ohne encode (komprimierte Antworten auf Range-Anfragen zerlegen die
// Datei falsch). Ginge /kartengrund/ an die Auskunft oder an die Oberfläche, bekäme MapLibre 404 oder index.html.
func TestNextLiefertDenKartengrund(t *testing.T) {
	caddy, err := os.ReadFile(filepath.Join("..", "..", "deploy", "next", "Caddyfile"))
	if err != nil {
		t.Fatal(err)
	}
	compose, err := os.ReadFile(filepath.Join("..", "..", "deploy", "next", "compose.yml"))
	if err != nil {
		t.Fatal(err)
	}
	zeile := regexp.MustCompile(`(?m)^\s*@daten path (.+)$`).FindSubmatch(caddy)
	if zeile == nil {
		t.Fatal("deploy/next/Caddyfile hat keine Zeile @daten path …")
	}
	for _, m := range strings.Fields(string(zeile[1])) {
		if strings.HasPrefix("/kartengrund/stand.json", strings.TrimSuffix(m, "*")) && strings.HasSuffix(m, "*") || m == "/kartengrund/stand.json" {
			t.Errorf("/kartengrund/ geht in deploy/next/Caddyfile über %q an die Auskunft.", m)
		}
	}
	block := regexp.MustCompile(`(?s)\n\thandle /kartengrund/\* \{\n(.*?)\n\t\}`).FindSubmatch(caddy)
	if block == nil {
		t.Fatal("deploy/next/Caddyfile hat keinen Block handle /kartengrund/* { … }.")
	}
	inhalt := string(block[1])
	if !strings.Contains(inhalt, "file_server") || strings.Contains(inhalt, "encode") || strings.Contains(inhalt, "import komprimiert") {
		t.Errorf("handle /kartengrund/* soll Dateien ohne encode ausliefern:\n%s", inhalt)
	}
	wurzel := regexp.MustCompile(`root \* (\S+)`).FindStringSubmatch(inhalt)
	if wurzel == nil {
		t.Fatal("handle /kartengrund/* nennt kein root.")
	}
	// Der Ordner auf der VM muss genau dort im Container liegen, wo root plus Pfad hinzeigt
	einbindung := "/daten/oepnv/karte/kartengrund:" + wurzel[1] + "/kartengrund:ro"
	if !strings.Contains(string(compose), einbindung) {
		t.Errorf("deploy/next/compose.yml bindet den Kartengrund nicht als %s ein.", einbindung)
	}
}
