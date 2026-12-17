// Vor dem ersten Bild, damit die Seite nicht erst hell und dann dunkel erscheint (eigene Datei: die Seite erlaubt
// keine Skripte im HTML)
try { const m = localStorage.getItem("modus"); if (m === "hell" || m === "dunkel") document.documentElement.dataset.modus = m; } catch {}
