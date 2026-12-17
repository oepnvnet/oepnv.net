# oepnv.net

[![CI](https://github.com/oepnvnet/server/actions/workflows/ci.yml/badge.svg)](https://github.com/oepnvnet/server/actions/workflows/ci.yml)
[![Lizenz: AGPL-3.0](https://img.shields.io/badge/Lizenz-AGPL--3.0-blue.svg)](LICENSE)

Freie Software, die den öffentlichen Verkehr in Deutschland lückenlos aufzeichnet (Sollfahrplan,
Echtzeit, Ausfälle, Gleiswechsel, Meldungen, Aufzugsstörungen) und daraus nachträglich ermittelt,
wie schnell man von A nach B gekommen wäre. Die Live-Instanz läuft unter **https://oepnv.net**.
Der interne Projektname und der Name des Programms lauten `fahrtenschreiber`.

> **English in short:** oepnv.net records German public transport data (timetables, real-time feeds,
> cancellations, platform changes, elevator outages) and reconstructs what a trip from A to B would
> really have taken. It is written in Go, stores data in ClickHouse and is licensed under AGPL-3.0.
> The documentation and most code comments are in German. Issues and pull requests in English are
> welcome.

## Was drin steckt

| Baustein | Aufgabe |
|---|---|
| `sammler` | ruft über 17 Quellen laufend Daten ab (GTFS, GTFS-RT, IRIS, GBFS, DWD, Autobahn, NINA und weitere) und legt jede Antwort verlustfrei im Rohspeicher ab |
| `verarbeiter` | schreibt die Rohdaten nach ClickHouse: Fahrplan, Echtzeit, Meldungen, Anlagenstatus, Stammdaten |
| `auskunft` | rekonstruiert Reisen („von A nach B ab T“) mit Soll, realistischem Reisenden und rückblickend bestmöglicher Ankunft; liefert die Schnittstellen und die gebaute Oberfläche aus [oepnvnet/frontend](https://github.com/oepnvnet/frontend) |
| `gleise` | rechnet Strecken auf den Gleisen und Straßen von OpenStreetMap für die Karte |

Alle Bausteine stecken in einem Programm (`cmd/fahrtenschreiber`). Der Befehl wählt den Dienst, etwa
`fahrtenschreiber sammler` oder `fahrtenschreiber auskunft`. `fahrtenschreiber` ohne Argument listet alle Befehle.

## Schnellstart für Entwickler

Voraussetzung ist Go 1.26 oder neuer.

```bash
git clone https://github.com/oepnvnet/server.git
cd server
go test ./...
go build -o fahrtenschreiber ./cmd/fahrtenschreiber
./fahrtenschreiber einstellungen -konfig deploy/fahrtenschreiber.beispiel.toml
```

Die Tests laufen ohne Datenbank und ohne Netz. Tests gegen ein echtes ClickHouse starten, sobald
`FS_TEST_CLICKHOUSE` gesetzt ist (Einzelheiten in [CONTRIBUTING.md](CONTRIBUTING.md)).

## Mitmachen

Beiträge sind willkommen: Fehlerberichte, Verbesserungen an Quellen und Parsern, neue Auswertungen,
Übersetzungen, Dokumentation und Korrekturen an den Daten. [CONTRIBUTING.md](CONTRIBUTING.md) beschreibt
den Weg vom Issue zum Pull Request. Fragen und Ideen gehören in die
[Diskussionen](https://github.com/oepnvnet/server/discussions). Für den Umgang miteinander gilt der
[Verhaltenskodex](CODE_OF_CONDUCT.md). Sicherheitslücken meldest du vertraulich nach [SECURITY.md](SECURITY.md).

Gute Einstiege:

- Issues mit dem Label `good first issue`
- eine weitere Datenquelle anbinden (Einstellungen unter `quellen.<name>`, Parser unter `internal/verarbeitung`)
- Texte und Fehlermeldungen verständlicher machen
- Tests für Randfälle in Fahrplan und Echtzeit ergänzen

## Eigene Instanz betreiben

`docker compose` im Ordner `deploy` startet alle Dienste, `deploy/oberflaeche.sh` holt die gebaute Oberfläche. Die
Schritte stehen in [docs/betrieb.md](docs/betrieb.md). Beachte:

- Für viele Quellen brauchst du eigene Zugangsdaten, etwa über den DB API Marketplace. Dieses Repository
  enthält keine Daten und keine Schlüssel. Zugangsdaten gehören in `deploy/.env`, die Datei liegt nie im Git.
- Jede Quelle hat eigene Nutzungsbedingungen. Prüfe sie, bevor du Daten veröffentlichst.
- Die AGPL-3.0 verlangt, dass Nutzer einer veränderten Fassung deren Quellcode erhalten. Die Einstellung
  `editor.quellcode_url` verweist auf den Quellcode deiner Fassung.
- Der Hinweis „Betrieben mit oepnv.net“ bleibt in der Oberfläche stehen (zusätzliche Bedingung in [NOTICE](NOTICE)).
- Trag deine öffentliche Instanz in [INSTANCES.md](INSTANCES.md) ein. Das hilft anderen, sie zu finden, und
  zeigt, wo die Software läuft.

## Dokumentation

| Dokument | Inhalt |
|---|---|
| [docs/betrieb.md](docs/betrieb.md) | Einrichtung, Befehle, Einstellungen, Betrieb |
| [docs/entscheidungen.md](docs/entscheidungen.md) | Alle Entscheidungen mit Begründung |
| [docs/superpowers/specs](docs/superpowers/specs) | Entwürfe der Teilprojekte |
| [docs/recherche](docs/recherche) | Datenquellen, Namen, Quellenkatalog |
| [PRODUCT.md](PRODUCT.md) | Zielgruppen und Haltung; die Gestaltung steht in [oepnvnet/style](https://github.com/oepnvnet/style) |
| [CHANGELOG.md](CHANGELOG.md) | Änderungen je Version |

## Lizenz

[GNU Affero General Public License, Version 3](LICENSE), dazu die zusätzliche Bedingung in [NOTICE](NOTICE).
Die eingebettete Schrift Archivo steht unter der SIL Open Font License (`internal/abfrage/schrift/OFL.txt`).
Die Lizenzen der Datenquellen (etwa ODbL für OpenStreetMap) gelten für die Daten, die du abrufst.
