package statusseite

import (
	"sort"
	"strings"
)

// oeffentlich sind die Namen der Quellen auf der Statusseite, wie sie Besucher kennen. Schlüssel ist der Name der
// Quelle in der Konfiguration ([quellen.<name>]).
var oeffentlich = map[string]string{
	"delfi_gtfs":           "Sollfahrplan gtfs.de",
	"gtfsde_rt":            "Echtzeit gtfs.de",
	"db_gtfs":              "Sollfahrplan DB",
	"db_gtfs_rt":           "Echtzeit DB",
	"iris":                 "DB IRIS",
	"iris_stationen":       "DB IRIS Stationen",
	"vbb_rt":               "Echtzeit VBB",
	"delfi_original_gtfs":  "Sollfahrplan DELFI",
	"delfi_original_rt":    "Echtzeit DELFI",
	"vbn_gtfs":             "Sollfahrplan VBN",
	"nahsh_gtfs":           "Sollfahrplan NAH.SH",
	"vbn_rt":               "Echtzeit VBN",
	"regional_gtfs":        "Sollfahrpläne der Verbünde",
	"autobahn":             "Autobahn",
	"callabike":            "Call a Bike",
	"callabike_stammdaten": "Call a Bike Stationen",
	"gbfs_de":              "Leihräder und Roller",
	"dwd_warnungen":        "DWD Unwetterwarnungen",
	"nina":                 "NINA Warnungen",
	"stada":                "DB Bahnhofsdaten",
	"ris_stations":         "DB RIS Stationen",
	"ris_stationsdetails":  "DB RIS Bahnsteige",
	"fasta":                "DB Aufzüge und Rolltreppen",
	"openstation_netex":    "OpenStation Anlagen",
	"openstation_siri":     "OpenStation Echtzeit",
}

// QuellName liefert den Namen einer Quelle für Besucher; unbekannte Quellen ohne Unterstriche.
func QuellName(schluessel string) string {
	if n, ok := oeffentlich[schluessel]; ok {
		return n
	}
	return strings.ReplaceAll(schluessel, "_", " ")
}

func quellNamen(schluessel []string) []string {
	if len(schluessel) == 0 {
		return nil
	}
	n := make([]string, len(schluessel))
	for i, s := range schluessel {
		n[i] = QuellName(s)
	}
	sort.Strings(n)
	return n
}
