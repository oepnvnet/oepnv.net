package verarbeitung

import (
	"testing"
	"time"
)

var umweltAb = UmweltKontext{Ab: time.Date(2026, 10, 6, 0, 0, 0, 0, time.UTC)}

// Echte Datei der WarnWetter-App für den 15.12.2026.
func TestWarnWetter(t *testing.T) {
	p := NeuWarnWetter()
	p.setzeUmwelt(umweltAb)
	a := verarbeite(t, p, antwort("dwd_warnwetter", "x/opendata_wettermeldung_20261215.geojson.bz2", testZeit, testdatei(t, "warnwetter_20261215.geojson.bz2")))
	e := a.z["umwelt_ereignis"]
	if len(e) < 100 {
		t.Fatalf("%d Meldungen", len(e))
	}
	w := e[0]
	if w[1] != "wind" || w[2] != "8268805" || w[3] != "WIND_STARK" || !w[4].(time.Time).Equal(time.UnixMilli(1797295420869).UTC().Truncate(time.Second)) ||
		*w[6].(*float32) != 49.49 || *w[7].(*float32) != 7.92 || w[12].(map[string]string)["ort"] != "Enkenbach-Alsenborn" {
		t.Fatalf("erste Meldung: %v", w)
	}
	arten := map[any]int{}
	for _, z := range e {
		arten[z[1]]++
		if d := z[4].(time.Time); d.Before(time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)) || d.After(time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)) {
			t.Fatalf("Meldung außerhalb des Tages: %v", z)
		}
	}
	if arten["regen"] == 0 {
		t.Fatalf("Arten: %v", arten)
	}
}

// Echte Sofortmeldungen der Rotbuche 2026 (vier Stationen in Schleswig-Holstein) und ihre Stationen.
func TestPhaenologie(t *testing.T) {
	p := NeuPhaenologie()
	p.setzeUmwelt(umweltAb)
	a := verarbeite(t, p, antwort("dwd_phaenologie", "x/help/PH_Beschreibung_Phaenologie_Stationen_Sofortmelder.txt", testZeit, testdatei(t, "phaenologie_stationen.txt")))
	if o := a.z["umwelt_ort"]; len(o) != 4 || o[0][1] != "7592" || o[0][2] != "Büchen" {
		t.Fatalf("Stationen: %v", o)
	}
	a = verarbeite(t, p, antwort("dwd_phaenologie", "x/PH_Sofortmelder_Wildwachsende_Pflanze_Rotbuche_akt.txt", testZeit, testdatei(t, "phaenologie_rotbuche.txt")))
	e := a.z["umwelt_ereignis"]
	// je Station Blattverfärbung und Blattfall; der Blattaustrieb im April liegt vor umwelt.ab und ist keine gesuchte Phase
	if len(e) != 8 {
		t.Fatalf("%d Ereignisse, erwartet 8", len(e))
	}
	f := e[1]
	if f[1] != "laubfall" || f[2] != "7592|Rotbuche|2026|32" || f[3] != "Rotbuche" || !f[4].(time.Time).Equal(time.Date(2026, 11, 17, 0, 0, 0, 0, time.UTC)) ||
		!f[5].(time.Time).Equal(time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)) || f[6] == (*float32)(nil) {
		t.Fatalf("Blattfall in Büchen: %v", f)
	}
}

// Echte Antwort für die 1. Bundesliga 2026/27, die ersten drei Spiele.
func TestOpenLigaDB(t *testing.T) {
	p := NeuOpenLigaDB()
	p.setzeUmwelt(UmweltKontext{Ab: time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)})
	a := verarbeite(t, p, antwort("openligadb", "https://api.openligadb.de/getmatchdata/bl1/2026", testZeit, testdatei(t, "openligadb_bl1.json")))
	e := a.z["umwelt_ereignis"]
	if len(e) != 3 {
		t.Fatalf("%d Spiele", len(e))
	}
	s := e[0]
	if s[1] != "spiel" || s[2] != "83156" || s[3] != "FC Bayern München – VfB Stuttgart" || !s[4].(time.Time).Equal(time.Date(2026, 8, 28, 18, 30, 0, 0, time.UTC)) ||
		!s[5].(time.Time).Equal(time.Date(2026, 8, 28, 20, 30, 0, 0, time.UTC)) {
		t.Fatalf("Spiel: %v", s[:6])
	}
	if s[6] == (*float32)(nil) || *s[6].(*float32) < 48.2 || *s[6].(*float32) > 48.23 || s[11] != "https://www.wikidata.org/wiki/Q127429" || s[12].(map[string]string)["stadion"] != "Allianz-Arena" {
		t.Fatalf("Stadion: %v %v %v", s[6], s[11], s[12])
	}
	// vor umwelt.ab: nichts
	p = NeuOpenLigaDB()
	p.setzeUmwelt(umweltAb)
	if a = verarbeite(t, p, antwort("openligadb", "x", testZeit, testdatei(t, "openligadb_bl1.json"))); len(a.z["umwelt_ereignis"]) != 0 {
		t.Fatal("Spiele im August trotz umwelt.ab = 6.10.")
	}
}

// Echte Zeilen der drei RKI-Tabellen (Aachen im Oktober, Wochen 44 und 45 von 2026).
func TestRKI(t *testing.T) {
	p := NeuRKI()
	p.setzeUmwelt(umweltAb)
	a := verarbeite(t, p, antwort("rki", "https://raw.githubusercontent.com/robert-koch-institut/Abwassersurveillance_AMELAG/main/amelag_einzelstandorte.tsv", testZeit, testdatei(t, "rki_amelag.tsv")))
	w := a.z["umwelt_punkt"]
	// 12 Tage (1. bis 9.10. und 1. bis 9.11. je Datei), davon vor dem 6.10. fünf weg; jeder Tag hat die Kurve
	kurve, messung := 0, 0
	for _, z := range w {
		if z[2] != "05:Aachen" || z[3].(time.Time).Before(umweltAb.Ab) {
			t.Fatalf("Zeile: %v", z)
		}
		switch z[1] {
		case "abwasser_influenza_a_kurve":
			kurve++
		case "abwasser_influenza_a_messung":
			messung++
		default:
			t.Fatalf("Größe %v", z[1])
		}
	}
	if kurve == 0 || kurve > 12 || messung == 0 || messung >= kurve {
		t.Fatalf("%d Kurvenwerte, %d Messungen", kurve, messung)
	}

	a = verarbeite(t, p, antwort("rki", "x/IfSG_Influenzafaelle.tsv", testZeit, testdatei(t, "rki_influenza.tsv")))
	g := a.z["umwelt_gebiet"]
	if len(g) == 0 || g[0][1] != "influenza_faelle" && g[0][1] != "influenza_inzidenz" || g[0][2] != "land" || g[0][3] != "00" ||
		!g[0][4].(time.Time).Equal(time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC)) || g[0][5] != uint32(604800) {
		t.Fatalf("Influenza: %v", g[:1])
	}
	a = verarbeite(t, p, antwort("rki", "x/ARE-Konsultationsinzidenz.tsv", testZeit, testdatei(t, "rki_are.tsv")))
	g = a.z["umwelt_gebiet"]
	if len(g) == 0 || g[0][1] != "are_konsultationen_je_100000" || g[0][3] != "00" || g[0][6] != float32(1337) {
		t.Fatalf("ARE: %v", g[:1])
	}
	for _, z := range g {
		if len(z[3].(string)) != 2 {
			t.Fatalf("Land %q nicht zweistellig", z[3])
		}
	}
}
