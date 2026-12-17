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
