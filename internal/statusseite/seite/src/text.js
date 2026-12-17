// Wörter und Zahlen der Statusseite. Zeiten gelten in Europe/Berlin, wie die Tage im Verlauf.

const ZONE = "Europe/Berlin";
const uhrzeitForm = new Intl.DateTimeFormat("de-DE", { timeZone: ZONE, hour: "2-digit", minute: "2-digit" });
const tagForm = new Intl.DateTimeFormat("de-DE", { timeZone: ZONE, day: "numeric", month: "long" });
const tagJahrForm = new Intl.DateTimeFormat("de-DE", { timeZone: ZONE, day: "numeric", month: "long", year: "numeric" });
const kurzForm = new Intl.DateTimeFormat("de-DE", { timeZone: ZONE, day: "numeric", month: "short" });

export const uhrzeit = (iso) => `${uhrzeitForm.format(new Date(iso))} Uhr`;
// JJJJ-MM-TT ist ein Kalendertag; mittags gelesen, damit keine Zeitzone ihn verschiebt
const kalendertag = (tag) => new Date(`${tag}T12:00:00Z`);
export const tagName = (tag) => tagForm.format(kalendertag(tag));
export const tagMitJahr = (tag) => tagJahrForm.format(kalendertag(tag));
const berlinTag = (iso) => new Intl.DateTimeFormat("sv-SE", { timeZone: ZONE }).format(new Date(iso));

/** Dauer in Minuten als Wörter: „45 Minuten“, „2 Stunden 5 Minuten“, „3 Tage“ */
export function dauer(min) {
  if (min < 1) return "unter einer Minute";
  if (min < 60) return min === 1 ? "eine Minute" : `${min} Minuten`;
  if (min >= 2880) return `${Math.round(min / 1440)} Tage`;
  const h = Math.floor(min / 60), m = min % 60;
  const stunden = h === 1 ? "eine Stunde" : `${h} Stunden`;
  return m ? `${stunden} ${m === 1 ? "eine Minute" : `${m} Minuten`}` : stunden;
}

/** Was an einem Tag war, für die Tagesreihe */
export function tagText(t) {
  const name = tagName(t.tag);
  if (!t.gemessen_min) return `${name}: keine Messung`;
  const teile = [];
  if (t.ausfall_min) teile.push(`${dauer(t.ausfall_min)} ausgefallen`);
  if (t.gestoert_min) teile.push(`${dauer(t.gestoert_min)} gestört`);
  return `${name}: ${teile.length ? teile.join(", ") : "ohne Störung"}`;
}

/** Anteil 0 bis 1 als Prozent mit einer Stelle, 100 % nur ohne jede Störung */
export function prozent(anteil) {
  const p = Math.floor(anteil * 1000) / 10;
  return `${p.toLocaleString("de-DE", { minimumFractionDigits: p === 100 ? 0 : 1, maximumFractionDigits: 1 })} %`;
}

/** Alter in Sekunden, kurz: „vor 40 s“, „vor 12 min“, „vor 3 h“, „vor 2 Tagen“ */
export function vor(s) {
  if (s < 90) return `vor ${Math.max(0, Math.round(s))} s`;
  if (s < 5400) return `vor ${Math.round(s / 60)} min`;
  if (s < 172800) return `vor ${Math.round(s / 3600)} h`;
  return `vor ${Math.round(s / 86400)} Tagen`;
}

const ZUSTAND = { gestoert: "gestört", ausfall: "ausgefallen" };

/** Überschrift: alles gut, oder welche Teile gestört oder ausgefallen sind */
export function ueberschrift(stand) {
  if (!stand || stand.gesamt === "unbekannt") return "Gerade keine Messwerte.";
  if (stand.gesamt === "gut") return "Alles läuft.";
  const saetze = [];
  for (const z of ["ausfall", "gestoert"]) {
    const namen = stand.teile.filter((t) => t.zustand === z).map((t) => t.name);
    if (!namen.length) continue;
    const liste = namen.length === 1 ? namen[0] : `${namen.slice(0, -1).join(", ")} und ${namen.at(-1)}`;
    saetze.push(`${saetze.length ? "die" : "Die"} ${liste} ${namen.length === 1 ? "ist" : "sind"} ${ZUSTAND[z]}`);
  }
  return `${saetze.join(", ")}.`;
}

/** Zeitraum einer Störung: „17. Dez., 09:10 bis 09:35 Uhr“, über Mitternacht mit beiden Tagen, offen mit „seit“ */
export function zeitraum(v) {
  const beginn = new Date(v.beginn);
  if (!v.ende) return `seit ${kurzForm.format(beginn)}, ${uhrzeit(v.beginn)}`;
  const gleicherTag = berlinTag(v.beginn) === berlinTag(v.ende);
  return gleicherTag
    ? `${kurzForm.format(beginn)}, ${uhrzeitForm.format(beginn)} bis ${uhrzeit(v.ende)}`
    : `${kurzForm.format(beginn)}, ${uhrzeit(v.beginn)} bis ${kurzForm.format(new Date(v.ende))}, ${uhrzeit(v.ende)}`;
}
