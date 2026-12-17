# Changelog

Versionen nach semver: PATCH für Fehlerbehebungen, MINOR für neue Funktionen, MAJOR für Brüche
in Konfiguration, Datenformat oder API.

## Unveröffentlicht

## 0.3.3 (17.12.2026)

## 0.3.2 (17.12.2026)

- Das Repository liegt jetzt in der Organisation `oepnvnet` unter https://github.com/oepnvnet/server. Der Modulpfad
  lautet `github.com/oepnvnet/server`; Links, Vorgaben (`editor.quellcode_url`, Nutzeragent, `AKTUALISIEREN_QUELLE`)
  und Anleitungen zeigen auf die neue Adresse.

## 0.3.1 (07.12.2026)

- `deploy/aktualisieren.sh` meldet beim ersten Lauf ohne Datei `VERSION` „unbekannt“ und schreibt keine Fehlerzeile mehr.

## 0.3.0 (07.12.2026)

- Neu: `deploy/aktualisieren.sh` holt einen Tag von GitHub, bringt die Dateien auf diesen Stand, sichert das laufende Image als
  Rückweg und ruft `ausrollen.sh` auf (`sudo bash aktualisieren.sh [vX.Y.Z]`). Einstellungen: `AKTUALISIEREN_QUELLE`,
  `AKTUALISIEREN_AUSROLLEN`, `AKTUALISIEREN_BILD`, `AKTUALISIEREN_BILDER_BEHALTEN`. Beschreibung in `docs/betrieb.md`.

## 0.2.1 (07.12.2026)

- Sicherheit: `golang.org/x/image` auf 0.48.0 und OpenTelemetry (`otel`, `otel/trace`) auf 1.48.0 aktualisiert. Das schließt
  vier Meldungen von Dependabot (TIFF- und Palettenbilder in `x/image`, Längenbegrenzung in `otel/trace`).

## 0.2.0 (07.12.2026)

- Der Quellcode ist öffentlich unter https://github.com/brightcolor/oepnv.net, Lizenz AGPL-3.0 mit zusätzlicher
  Bedingung nach Abschnitt 7 (b) in `NOTICE`.
- Die Kopfzeile zeigt „Betrieben mit oepnv.net“ und einen Link „Quellcode“. Die neue Einstellung `editor.quellcode_url`
  legt fest, wohin der Link zeigt (Vorgabe: dieses Repository).
- Neu im Repository: `README.md` für Mitwirkende, `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`, `SECURITY.md`,
  `INSTANCES.md`, Vorlagen für Issues und Pull Requests und eine CI mit GitHub Actions.
- Der Modulpfad lautet jetzt `github.com/brightcolor/oepnv.net`.
- Die Versionsnummer vergibt GitHub beim Merge eines Pull Requests nach `main`: Das Label `major`, `minor` oder
  `patch` bestimmt die Stufe (ohne Label `patch`), die CI trägt die Nummer ein und setzt das Tag `vX.Y.Z`.
  Neu sind `VERSION`, `bin/next-version`, `bin/set-version` und `.github/workflows/release.yml`. Der Ablauf steht
  in `CONTRIBUTING.md`.

## 0.1.0 (07.10.2026)

Erste Version mit Nummer. Sie fasst den Stand seit Projektbeginn am 05.10.2026 zusammen.

### Aufzeichnung

- Sammler mit 17 Quellen legt alle Antworten im Rohspeicher ab, mit zstd-Wörterbüchern und
  Nachverdichtung; Werkzeuge `rohauszug`, `rohbericht`, `woerterbuch`, `nachverdichten`.
- Verarbeiter schreibt Sollfahrplan (GTFS), Echtzeit (GTFS-RT), IRIS, Meldungen, Sharing (GBFS),
  Autobahn, DWD-Warnungen, Anlagenstatus, NeTEx-Bahnhöfe und Stammdaten nach ClickHouse;
  `neuaufbau` setzt eine Quelle zurück, `messbericht` zeigt den Stand der Datenbank.

### Rekonstruktion

- Dienst `auskunft` beantwortet „von A nach B ab T“ mit Soll, realistischem Reisenden und
  rückblickend bestmöglicher Ankunft; Orte als Name, Adresse, Koordinate oder Halt.
- Echtzeit fremder Quellen wird über Halte und Zeiten zugeordnet, auf mehreren Kernen
  (`auskunft.zuordnung_kerne`); fehlende Sollzeiten kommen aus Ersatzquellen.
- Verspätungskarte mit Strecken auf den Gleisen von OpenStreetMap (Befehl `gleise`) und
  NINA-Warnungen.
- Abfrage-Editor für Pünktlichkeit, Verspätung und Ausfälle je Dimension.
- Speicher der Auskunft verkleinert: geteilte Fahrtinhalte, gestraffte Listen, freier Speicher
  geht zurück ans System.

### Neu in dieser Version

- Versionsnummer: Befehl `version`, und jeder Dienst schreibt sie beim Start ins Log.

### Behoben

- NINA: Wettlauf beim gleichzeitigen Schreiben der Flächenkarte, gefunden mit `go test -race`.
