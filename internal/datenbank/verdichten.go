package datenbank

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// zaehlwerte sind die Spalten der verdichteten Tabellen nach den Schlüsseln (Reihenfolge wie im Schema).
// verteilung: je gefahrenem Halt mit Echtzeit eine 1 an der Stelle der angefangenen Verspätungsminute
// (0 bis 60, 61 = mehr); sumForEach legt Felder verschiedener Länge stellenweise zusammen.
const zaehlwerte = `count(), countIf(echtzeit = 1), countIf(echtzeit = 1 AND status = 'gefahren'),
  sumIf(toInt64(verspaetung_s), echtzeit = 1 AND status = 'gefahren'),
  countIf(echtzeit = 1 AND status IN ('ausgefallen', 'ausgelassen')),
  sumForEach(if(echtzeit = 1 AND status = 'gefahren',
    arrayPushBack(arrayWithConstant(least(61, greatest(0, toInt32(ceil(verspaetung_s / 60)))), toUInt64(0)), toUInt64(1)),
    CAST([] AS Array(UInt64))))`

// fahrtenwerte stehen in ankunft_tag zwischen dem Schlüssel und den Zählwerten: Fahrten und ausgefallene Fahrten
// je Tag, jeweils einzeln gezählt.
const fahrtenwerte = `uniqExact(fahrt), uniqExactIf(fahrt, status IN ('ausgefallen', 'ausgelassen'))`

// Verdichtungen nennt je verdichteter Tabelle den SELECT-Teil vor den Zählwerten und die Gruppierung. Vorwerte
// sind Zählwerte, die zwischen Schlüssel und den gemeinsamen Zählwerten stehen (nur ankunft_tag).
var (
	abfrageVerdichtetZaehlen = Benenne("verdichtet_zaehlen")
	abfrageVerdichten        = Benenne("verdichten")
	abfrageUnverdichteteTage = Benenne("unverdichtete_tage")
)

var Verdichtungen = []struct{ Tabelle, Schluessel, Vorwerte, Gruppen string }{
	{"ankunft_tag", "tag", fahrtenwerte, "tag"},
	{"ankunft_linie", "tag, stunde, wochentag, linie, betreiber, route_type, verkehrsmittel, bundesland, landkreis, tagesart, feiertag, ferien, wetter, wetter_ereignis, echtzeit_quelle, echtzeit", "",
		"tag, stunde, wochentag, linie, betreiber, route_type, verkehrsmittel, bundesland, landkreis, tagesart, feiertag, ferien, wetter, wetter_ereignis, echtzeit_quelle, echtzeit"},
	{"ankunft_bahnhof", "tag, wochentag, station, any(station_name), any(bundesland), any(landkreis), any(gemeinde), any(tagesart), any(feiertag), any(ferien), wetter, wetter_ereignis, linie, betreiber, route_type, verkehrsmittel, echtzeit_quelle, echtzeit, any(lat), any(lon)", "",
		"tag, wochentag, station, wetter, wetter_ereignis, linie, betreiber, route_type, verkehrsmittel, echtzeit_quelle, echtzeit"},
}

// VerdichteAnkunft baut die verdichteten Tabellen eines Tages aus ankunft FINAL neu: erst in eine
// Bautabelle, dann Tausch der Partition. Leser sehen immer einen vollständigen Tag. Die Bautabelle entsteht
// jedes Mal neu, so folgt sie neuen Spalten der Zieltabelle; die Spalten stehen ausdrücklich im INSERT.
func (c *ClickHouse) VerdichteAnkunft(ctx context.Context, tag time.Time) error {
	for _, v := range Verdichtungen {
		if err := c.verdichteTabelle(ctx, tag, v.Tabelle, v.Schluessel, v.Vorwerte, v.Gruppen); err != nil {
			return err
		}
	}
	return nil
}

// VerdichteFehlende baut nur die verdichteten Tabellen neu, die für den Tag keine Zeilen haben. Der Nachhollauf
// nutzt sie: Kommt eine neue verdichtete Tabelle hinzu, entsteht sie für alle alten Tage, ohne dass die
// vorhandenen Tabellen derselben Tage noch einmal gebaut werden.
func (c *ClickHouse) VerdichteFehlende(ctx context.Context, tag time.Time) error {
	for _, v := range Verdichtungen {
		var n uint64
		row := c.conn.QueryRow(ctx, abfrageVerdichtetZaehlen, "SELECT count() FROM "+v.Tabelle+" WHERE tag = '"+tag.Format("2006-01-02")+"'")
		if err := row.Scan(&n); err != nil {
			return fmt.Errorf("Verdichten von ankunft für den %s: Zeilen in %s lassen sich nicht zählen: %w", tag.Format("02.01.2006"), v.Tabelle, err)
		}
		if n > 0 {
			continue
		}
		if err := c.verdichteTabelle(ctx, tag, v.Tabelle, v.Schluessel, v.Vorwerte, v.Gruppen); err != nil {
			return err
		}
	}
	return nil
}

// verdichteTabelle baut eine verdichtete Tabelle für einen Tag neu (Bautabelle, Tausch der Partition).
func (c *ClickHouse) verdichteTabelle(ctx context.Context, tag time.Time, tabelle, schluessel, vorwerte, gruppen string) error {
	id := tag.Format("20060102")
	bau := tabelle + "_bau"
	werte := zaehlwerte
	if vorwerte != "" {
		werte = vorwerte + ", " + zaehlwerte
	}
	schritte := []string{
		"DROP TABLE IF EXISTS " + bau + " SYNC",
		"CREATE TABLE " + bau + " AS " + tabelle,
		"INSERT INTO " + bau + " (" + strings.Join(Spalten[tabelle], ", ") + ") SELECT " + schluessel + ", " + werte +
			" FROM ankunft FINAL WHERE tag = '" + tag.Format("2006-01-02") + "' GROUP BY " + gruppen,
		"ALTER TABLE " + tabelle + " REPLACE PARTITION ID '" + id + "' FROM " + bau,
		"DROP TABLE " + bau + " SYNC",
	}
	for _, s := range schritte {
		if err := c.conn.Exec(ctx, abfrageVerdichten, s); err != nil {
			return fmt.Errorf("Verdichten von ankunft für den %s (%s) fehlgeschlagen: %w", tag.Format("02.01.2006"), strings.Join(strings.Fields(s)[:3], " "), err)
		}
	}
	return nil
}

// UnverdichteteTage liefert die Tage mit Zeilen in ankunft, die in einer verdichteten Tabelle fehlen.
func (c *ClickHouse) UnverdichteteTage(ctx context.Context) ([]time.Time, error) {
	var teile []string
	for _, v := range Verdichtungen {
		teile = append(teile, "tag NOT IN (SELECT DISTINCT tag FROM "+v.Tabelle+")")
	}
	rows, err := c.conn.Query(ctx, abfrageUnverdichteteTage, "SELECT DISTINCT tag FROM ankunft_lauf WHERE zeilen > 0 AND ("+strings.Join(teile, " OR ")+") ORDER BY tag")
	if err != nil {
		return nil, fmt.Errorf("Unverdichtete Tage lassen sich nicht lesen: %w", err)
	}
	defer rows.Close()
	var tage []time.Time
	for rows.Next() {
		var t time.Time
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		tage = append(tage, t)
	}
	return tage, rows.Err()
}
