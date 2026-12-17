package abfrage

import "github.com/oepnvnet/server/internal/einstellungen"

// Ansicht liefert die Einstellungen der Darstellung unter / (editor.ansicht_*) in der Form, die die Seite liest.
func Ansicht(e einstellungen.Editor) map[string]any {
	return map[string]any{
		"name":            e.AnsichtName,
		"teilen_text_max": e.TeilenTextMax, "teilen_max_laenge": e.TeilenMaxLaenge,
		"gut_ab": e.AnsichtGutAb, "mittel_ab": e.AnsichtMittelAb, "min_halte_stunde": e.AnsichtMinHalteStunde, "min_halte_auswahl": e.AnsichtMinHalteAuswahl,
		"stunden_von": e.AnsichtStundenVon, "stunden_bis": e.AnsichtStundenBis, "umsteige_muster": e.AnsichtUmsteigeMuster,
		"heute_ab_stunde": e.AnsichtHeuteAbStunde, "lage_stunde": e.AnsichtLageStunde,
		"zahlen_tabellen": e.AnsichtZahlenTabellen, "zahlen_frueh_min": e.ZahlenFruehMin, "zahlen_tage_beschriftet": e.AnsichtZahlenTageBeschriftet, "zahlen_farben": e.AnsichtZahlenFarben,
		"reise_protokoll_zeilen": e.AnsichtReiseProtokollZeilen, "reise_versuche": e.AnsichtReiseVersuche, "reise_pause_ms": e.AnsichtReisePauseMs, "tafel_auffrischen_s": e.AnsichtTafelAuffrischenS, "strecken_max": e.AnsichtStreckenMax, "waechter_zeilen": e.AnsichtWaechterZeilen,
		"lade_protokoll_ab_ms": e.AnsichtLadeProtokollAbMs, "lade_protokoll_nachlauf_ms": e.AnsichtLadeProtokollNachlaufMs,
		"orte_stufen": e.AnsichtOrteStufen, "orte_faehnchen_max": e.AnsichtOrteFaehnchenMax, "orte_welle_ms": e.AnsichtOrteWelleMs,
		"orte_neigung": e.AnsichtOrteNeigung, "orte_drehung": e.AnsichtOrteDrehung, "orte_saeule_m": e.AnsichtOrteSaeuleM, "orte_hoehe_m": e.AnsichtOrteHoeheM,
		"puls_ab_zoom": e.AnsichtPulsAbZoom, "puls_zeitraffer": e.AnsichtPulsZeitraffer, "puls_auffrischen_ms": e.AnsichtPulsAuffrischen.D().Milliseconds(),
		"puls_kuerzester_takt_ms": e.AnsichtPulsKuerzesterTakt.D().Milliseconds(),
		"puls_stufen":             e.AnsichtPulsStufen, "puls_takt": e.AnsichtPulsTakt, "gelaende_kacheln": e.AnsichtGelaendeKacheln, "gelaende_kodierung": e.AnsichtGelaendeKodierung,
		"gelaende_max_zoom": e.AnsichtGelaendeMaxZoom, "gelaende_ueberhoehung": e.AnsichtGelaendeUeberhoehung, "gelaende_schummerung": e.AnsichtGelaendeSchummerung, "gelaende_quelle": e.AnsichtGelaendeQuelle, "orte_hinweis": e.AnsichtOrteHinweis,
		"suche_dimensionen": e.AnsichtSucheDimensionen, "linien_bei": e.AnsichtLinienBei, "listen": ansichtListen(e.AnsichtListen), "linien_seite": e.AnsichtLinienSeite, "anlagen_seite": e.AnsichtAnlagenSeite, "zahlen_live_ms": e.AnsichtZahlenLiveMs, "zahlen_auffrischen_s": e.AnsichtZahlenAuffrischenS,
		"lade_fenster_ab_ms": e.AnsichtLadeFensterAbMs, "lade_fenster_nachlauf_ms": e.AnsichtLadeFensterNachlaufMs, "lade_fenster_ohne": e.AnsichtLadeFensterOhne,
		"toleranzen": e.AnsichtToleranzen, "zeitraeume": e.AnsichtZeitraeume,
		"wiederholen": e.AnsichtWiederholen, "wiederholen_nach_ms": e.AnsichtWiederholenNach.D().Milliseconds(),
		"suche_treffer": e.AnsichtSucheTreffer, "suche_verzug_ms": e.AnsichtSucheVerzug.D().Milliseconds(), "suche_min_zeichen": e.AnsichtSucheMinZeichen,
		"ursachen_anzahl": e.AnsichtUrsachenAnzahl, "strecken_anzahl": e.AnsichtStreckenAnzahl, "marken_anzahl": e.AnsichtMarkenAnzahl,
		"ort_bahnhoefe": e.AnsichtOrtBahnhoefe, "karte_rand_px": e.AnsichtKarteRand,
		"karte_max_zoom": e.AnsichtKarteMaxZoom, "abschnitt_max_zoom": e.AnsichtAbschnittMaxZoom, "gleis_selten": e.AnsichtGleisSelten,
		"leih_ab_zoom": e.LeihAbZoom, "leih_umkreis": e.LeihUmkreis,
		"linie_tage": e.AnsichtLinieTage, "linie_wochentage": e.AnsichtLinieWochentage, "linie_bahnhoefe": e.AnsichtLinieBahnhoefe, "linie_min_halte": e.AnsichtLinieMinHalte,
		"verbindungen_anzahl": e.AnsichtVerbindungenAnzahl, "halte_anzahl": e.AnsichtHalteAnzahl, "suche_zug_muster": e.AnsichtSucheZugMuster,
		"vergleich_vorgabe": e.AnsichtVergleichVorgabe, "vergleich_abstaende": e.AnsichtVergleichAbstaende, "vergleich_schritt": e.AnsichtVergleichSchritt,
		"vergleich_art": e.AnsichtVergleichArt, "warnungen_aktuell_ms": e.AnsichtWarnungenAktuell.D().Milliseconds(),
		"unterschied_kennzahl": e.AnsichtUnterschiedKennzahl, "unterschied_messung": e.AnsichtUnterschiedMessung,
		"unterschied_absolut": e.AnsichtUnterschiedAbsolut, "unterschied_relativ": e.AnsichtUnterschiedRelativ, "unterschied_richtung": e.AnsichtUnterschiedRichtung,
		"unterschied_min_ankuenfte": e.AnsichtUnterschiedMinAnkuenfte, "unterschied_basis_min": e.AnsichtUnterschiedBasisMin, "unterschied_liste": e.AnsichtUnterschiedListe,
		"wetter_schwere": e.WetterSchwere, "wetter_fenster_min": int(e.WetterFenster.D().Minutes()),
	}
}

// ansichtListen zerlegt editor.ansicht_listen für die Seite; die Einträge sind beim Laden geprüft.
func ansichtListen(eintraege []string) []map[string]any {
	aus := []map[string]any{}
	for _, s := range eintraege {
		if d, m, k, bei, err := einstellungen.ListeEintrag(s); err == nil {
			aus = append(aus, map[string]any{"dimension": d, "mehrzahl": m, "kopf": k, "bei": bei})
		}
	}
	return aus
}
