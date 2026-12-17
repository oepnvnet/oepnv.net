<script>
  import "@oepnvnet/style/grund.css";
  import { Kopf, Tagesreihe, Verweis, Zustand } from "@oepnvnet/style";
  import { dauer, prozent, tagMitJahr, tagName, tagText, uhrzeit, ueberschrift, vor, zeitraum } from "./text.js";

  // Dieselben Seiten wie im Kopf von oepnv.net, dazu diese
  const SEITEN = [
    { wert: "ueberblick", name: "Überblick", href: "https://oepnv.net/" },
    { wert: "reise", name: "Reise", href: "https://oepnv.net/verbindung" },
    { wert: "zahlen", name: "Zahlen", href: "https://oepnv.net/zahlen" },
    { wert: "status", name: "Status", href: "/" },
  ];
  const MEHR = [{ wert: "quellcode", name: "Quellcode", href: "https://github.com/oepnvnet/server", extern: true }];
  const STUFE = { gut: "gut", gestoert: "zaeh", ausfall: "schlecht" };
  const WORT = { gut: "Läuft", gestoert: "Gestört", ausfall: "Ausgefallen" };
  const NEU_LADEN = 30_000; // so oft misst der Dienst
  const VERALTET = 180_000;

  // Der Dienst setzt den Stand in die Seite; danach holt sie ihn alle 30 Sekunden neu
  function gesetzt() {
    try { return JSON.parse(document.getElementById("stand")?.textContent ?? "null"); } catch { return null; }
  }
  let stand = $state(gesetzt());
  let fehlt = $state(false);
  let jetzt = $state(Date.now());

  async function hole() {
    try {
      const r = await fetch("/status.json", { cache: "no-cache" });
      if (!r.ok) throw new Error(String(r.status));
      stand = await r.json();
      fehlt = false;
    } catch {
      fehlt = true;
    }
    jetzt = Date.now();
  }
  $effect(() => {
    if (!stand) hole();
    const t = setInterval(hole, NEU_LADEN);
    return () => clearInterval(t);
  });

  const alt = $derived(!stand?.stand || jetzt - Date.parse(stand.stand) > VERALTET);
  const teile = $derived(stand?.teile ?? []);
  let alleQuellen = $state(false);
  let alleVorfaelle = $state(false);
  const vorfaelle = $derived(stand?.vorfaelle ?? []);
  const gezeigt = $derived(alleVorfaelle ? vorfaelle : vorfaelle.slice(0, 10));
</script>

<div class="rahmen">
<Kopf eintraege={SEITEN} mehr={MEHR} aktuell="status" start="https://oepnv.net/" suche={false} />

<main>
  <h1>{alt && stand?.gesamt !== "unbekannt" ? "Gerade keine Messwerte." : ueberschrift(stand)}</h1>
  <p class="leise stand">
    {#if stand?.stand}Gemessen um {uhrzeit(stand.stand)}.{/if}
    {#if alt && stand?.stand}Neuere Messwerte fehlen{fehlt ? ", die Statusseite ist gerade nicht erreichbar" : ""}.{/if}
    {#if !stand && fehlt}Die Statusseite ist gerade nicht erreichbar.{/if}
  </p>

  {#each teile as t (t.schluessel)}
    <section class="teil" aria-labelledby="teil-{t.schluessel}">
      <div class="lage">
        <div class="name">
          <h2 id="teil-{t.schluessel}">{t.name}</h2>
          {#if t.zustand in STUFE && !alt}<Zustand stufe={STUFE[t.zustand]}>{WORT[t.zustand]}</Zustand>{/if}
        </div>
        <p>{alt ? "Gerade keine Messwerte." : t.satz}</p>
        {#if t.betroffen?.length && !alt}<p class="betroffen">{t.betroffen.join(", ")}</p>{/if}
        {#if t.verfuegbar != null}
          <p class="leise">{prozent(t.verfuegbar)} ohne Störung seit {tagName(stand.messbeginn)}</p>
        {/if}
      </div>
      <Tagesreihe class="reihe" name="{t.name}, letzte {t.tage.length} Tage" tage={t.tage.map((d) => ({ tag: d.tag, stufe: d.stufe, text: tagText(d) }))} />
      {#if t.quellen?.length && !alt}
        <div class="quellen">
          <button type="button" class="mehr" aria-expanded={alleQuellen} aria-controls="quellen" onclick={() => (alleQuellen = !alleQuellen)}>
            {alleQuellen ? "Quellen ausblenden" : `Alle ${t.quellen.length} Quellen zeigen`}
          </button>
          {#if alleQuellen}
            <ul id="quellen" class="liste">
              {#each t.quellen as q (q.name)}
                <li class:gestoert={q.zustand !== "gut"}>
                  <span class="qname">{q.name}</span>
                  <!-- Wie weit der letzte Abruf von der Grenze entfernt ist, ab der die Quelle als gestört gilt -->
                  <span class="spur" aria-hidden="true"><span style:width="{Math.min(100, (q.alter_s / q.grenze_s) * 100)}%"></span></span>
                  <span class="alter">{vor(q.alter_s)}</span>
                </li>
              {/each}
            </ul>
          {/if}
        </div>
      {/if}
    </section>
  {/each}

  {#if stand}
    <section class="vorfaelle" aria-labelledby="vorfaelle">
      <h2 id="vorfaelle">Störungen</h2>
      {#if !vorfaelle.length}
        <p class="leise">Keine Störung seit Beginn der Messung am {tagMitJahr(stand.messbeginn ?? stand.stand.slice(0, 10))}.</p>
      {:else}
        <ul class="liste">
          {#each gezeigt as v (v.teil + v.beginn)}
            <li class="vorfall">
              <span class="wann">{zeitraum(v)}</span>
              <span class="was">
                <Zustand stufe={v.ausfall ? "schlecht" : "zaeh"}>{v.name}</Zustand>
                {#if v.betroffen?.length}<span class="leise">{v.betroffen.join(", ")}</span>{/if}
              </span>
              <span class="dauer leise">{v.ende ? dauer(v.dauer_min) : `dauert an, ${dauer(v.dauer_min)}`}</span>
            </li>
          {/each}
        </ul>
        {#if vorfaelle.length > 10}
          <button type="button" class="mehr" onclick={() => (alleVorfaelle = !alleVorfaelle)}>
            {alleVorfaelle ? "Nur die letzten zehn zeigen" : `Alle ${vorfaelle.length} Störungen zeigen`}
          </button>
        {/if}
      {/if}
    </section>
  {/if}
</main>

<footer>
  <p>
    Betrieben mit <Verweis href="https://github.com/oepnvnet/server" target="_blank" rel="noopener">oepnv.net</Verweis>,
    freie Software unter AGPL-3.0.
  </p>
</footer>
</div>

<style>
  /* Dasselbe Raster wie oepnv.net: 1180 Pixel, 24 Pixel Rand, auf dem Telefon 16 */
  .rahmen { width: 100%; max-width: 1180px; min-height: 100dvh; margin: 0 auto; padding: 0 var(--a-5); }
  main { padding-top: var(--a-6); padding-bottom: var(--a-7); }
  .stand { margin-top: var(--a-2); min-height: 1.45em; }

  /* Ein Teil je Zeile: links was gerade ist, rechts die 90 Tage */
  .teil { display: grid; grid-template-columns: 300px minmax(0, 1fr); column-gap: var(--a-6); row-gap: var(--a-3); padding: var(--a-5) 0;
    border-top: 1px solid var(--linie); }
  .teil:first-of-type { margin-top: var(--a-6); }
  .name { display: flex; align-items: baseline; gap: var(--a-3); flex-wrap: wrap; }
  .name h2 { font-size: var(--t-abschnitt); line-height: 1.3; }
  .name :global(.zustand) { font-size: var(--t-klein); }
  .lage p { margin-top: var(--a-1); }
  .lage .leise { font-size: var(--t-klein); }
  .betroffen { color: var(--tinte-2); }
  .teil :global(.reihe) { align-self: start; padding-top: var(--a-1); }
  .quellen { grid-column: 1 / -1; }

  /* Knopf als Text: weitere Zeilen zeigen; 44 Pixel hoch zum Tippen */
  .mehr { height: var(--h); padding: 0; border: 0; background: none; color: var(--tinte); font-weight: 500; cursor: pointer; text-decoration: underline;
    text-decoration-color: var(--linie-2); text-underline-offset: 4px; }
  .mehr:hover { text-decoration-color: currentColor; }

  .liste { list-style: none; margin: 0; padding: 0; }
  .quellen .liste { display: grid; grid-template-columns: repeat(auto-fill, minmax(320px, 1fr)); column-gap: var(--a-6); }
  .quellen li { display: grid; grid-template-columns: minmax(0, 1fr) 80px 72px; align-items: center; gap: var(--a-3); min-height: 36px;
    border-bottom: 1px solid var(--linie); font-size: var(--t-klein); }
  .qname { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .spur { height: 4px; border-radius: 2px; background: var(--linie); overflow: hidden; }
  .spur span { display: block; height: 100%; border-radius: 2px; background: var(--tinte-3); }
  .gestoert .spur span { background: var(--f-schlecht); }
  .gestoert .qname, .gestoert .alter { color: var(--schlecht); font-weight: 600; }
  .alter { text-align: right; color: var(--tinte-2); font-variant-numeric: tabular-nums; }

  .vorfaelle { margin-top: var(--a-6); padding-top: var(--a-5); border-top: 1px solid var(--linie); }
  .vorfaelle h2 { font-size: var(--t-abschnitt); line-height: 1.3; margin-bottom: var(--a-3); }
  .vorfall { display: grid; grid-template-columns: 300px minmax(0, 1fr) auto; column-gap: var(--a-6); row-gap: var(--a-1); padding: var(--a-3) 0;
    border-bottom: 1px solid var(--linie); }
  .was { display: flex; flex-wrap: wrap; gap: var(--a-1) var(--a-3); align-items: baseline; }
  .wann { font-variant-numeric: tabular-nums; }

  footer { padding-top: var(--a-5); padding-bottom: var(--a-7); font-size: var(--t-klein); color: var(--tinte-2); }

  @media (max-width: 860px) {
    .teil { grid-template-columns: minmax(0, 1fr); }
    .vorfall { grid-template-columns: minmax(0, 1fr) auto; }
    .vorfall .wann { grid-column: 1 / -1; }
  }
  @media (max-width: 640px) {
    .rahmen { padding: 0 var(--a-4); }
    main { padding-top: var(--a-5); }
    .quellen .liste { grid-template-columns: minmax(0, 1fr); }
    .quellen li { grid-template-columns: minmax(0, 1fr) 56px 64px; }
  }
</style>
