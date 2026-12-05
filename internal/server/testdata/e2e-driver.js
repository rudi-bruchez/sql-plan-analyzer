// Drives the real page in a real browser over the Chrome DevTools Protocol
// and prints one JSON object of observations; e2e_test.go does the
// asserting, this file only looks and clicks. Adapted from sqltop's
// internal/web/testdata/e2e-driver.js.
//
// Deno rather than a Go WebSocket library: the protocol needs a WebSocket
// and Go's standard library has none.
//
//   deno run --allow-net=127.0.0.1 e2e-driver.js <pageURL> <cdpPort> <textURL>
"use strict";

const [pageURL, cdpPort, textURL] = Deno.args;
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

const target = await (await fetch(
  `http://127.0.0.1:${cdpPort}/json/new?about:blank`,
  { method: "PUT" },
)).json();

const ws = new WebSocket(target.webSocketDebuggerUrl);
await new Promise((resolve, reject) => {
  ws.addEventListener("open", resolve);
  ws.addEventListener("error", reject);
});

let id = 0;
const pending = new Map();
const send = (method, params) => new Promise((resolve) => {
  const n = ++id;
  pending.set(n, resolve);
  ws.send(JSON.stringify({ id: n, method, params: params || {} }));
});

// Everything the browser complains about, and every dialog it opens. A
// dialog is dismissed at once, or the page would stay blocked on it.
const problems = [];
const dialogs = [];
ws.addEventListener("message", (e) => {
  const m = JSON.parse(e.data);
  if (m.id && pending.has(m.id)) {
    pending.get(m.id)(m);
    pending.delete(m.id);
    return;
  }
  if (m.method === "Page.javascriptDialogOpening") {
    dialogs.push(m.params.type + ": " + m.params.message);
    send("Page.handleJavaScriptDialog", { accept: false });
  }
  if (m.method === "Runtime.exceptionThrown") {
    problems.push("exception: " + (m.params.exceptionDetails.exception?.description || m.params.exceptionDetails.text));
  }
  if (m.method === "Log.entryAdded" && m.params.entry.level === "error") {
    problems.push("log: " + m.params.entry.text + " " + (m.params.entry.url || ""));
  }
  if (m.method === "Network.loadingFailed" && !m.params.canceled) {
    problems.push("request failed: " + m.params.errorText + " " + (m.params.type || ""));
  }
});

// Installed before any page script runs, so a violation raised while the
// page loads is recorded too. CDP-injected scripts are not subject to CSP.
const watcher = `(() => {
  globalThis.__csp = [];
  document.addEventListener("securitypolicyviolation", (e) => {
    globalThis.__csp.push(e.violatedDirective + " blocked " + e.blockedURI + " " + (e.sample || ""));
  }, true);
})()`;

await send("Runtime.enable");
await send("Log.enable");
await send("Network.enable");
await send("Page.enable");
await send("Page.addScriptToEvaluateOnNewDocument", { source: watcher });
await send("Emulation.setDeviceMetricsOverride", { width: 1600, height: 1000, deviceScaleFactor: 1, mobile: false });

const ev = async (expr) => {
  const r = await send("Runtime.evaluate", { expression: expr, returnByValue: true, awaitPromise: true });
  if (r.result.exceptionDetails) {
    throw new Error("evaluate failed: " + JSON.stringify(r.result.exceptionDetails));
  }
  return r.result.result.value;
};
const json = async (expr) => JSON.parse(await ev("JSON.stringify(" + expr + ")"));
const until = async (expr, ms = 15000) => {
  for (let t = 0; t < ms; t += 100) {
    try {
      if (await ev(expr)) return true;
    } catch { /* the page is not up yet */ }
    await sleep(100);
  }
  return false;
};

const out = { problems, dialogs, plans: {} };

// What a string turned into markup would leave behind.
const injected = `(() => ({
  scripts: document.querySelectorAll("script").length,
  imgX: document.querySelectorAll('img[src="x"]').length,
  onerror: document.querySelectorAll("[onerror]").length,
  jsURL: [...document.querySelectorAll("[href],[src],[action],[*|href]")]
    .filter((el) => /^\s*javascript:/i.test(el.getAttribute("href") || el.getAttribute("src") || el.getAttribute("action") || el.getAttributeNS("http://www.w3.org/1999/xlink", "href") || "")).length,
}))()`;

// Every text the page showed while it was driven, so that a string shown on
// one tab only is still found; and the most markup a plan string ever left
// in the page, for the same reason: a grid that renders a string as markup
// leaves its elements only while its tab is open.
let seen = "";
// worst is reset for each plan, so that a failure names the plan that
// caused it; total covers the whole run.
let worst = {};
const total = {};
const look = async () => {
  seen += "\n" + await ev("document.body.textContent");
  const now = await json(injected);
  for (const [k, v] of Object.entries(now)) {
    worst[k] = Math.max(worst[k] ?? 0, v);
    total[k] = Math.max(total[k] ?? 0, v);
  }
};

const clickAll = (selector) => ev(`(() => {
  const els = [...document.querySelectorAll(${JSON.stringify(selector)})];
  for (const el of els) el.dispatchEvent(new MouseEvent("click", { bubbles: true }));
  return els.length;
})()`);

const openTab = async (label) => {
  const ok = await ev(`(() => {
    const b = [...document.querySelectorAll("button[role=tab]")].find((x) => x.textContent.trim().startsWith(${JSON.stringify(label)}));
    if (!b) return false;
    b.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    return true;
  })()`);
  await sleep(300);
  return ok;
};

// The text of each place the hostile plan's strings are shown, read where
// they are, so that one field showing a string wrongly cannot hide behind
// another that shows it right.
const cellsOf = (label) => json(`(() => {
  const ths = [...document.querySelectorAll("section.tabs thead tr:first-child th")];
  const i = ths.findIndex((th) => th.textContent.replace(/[▲▼]/g, "").trim() === ${JSON.stringify(label)});
  if (i < 0) return null;
  return [...document.querySelectorAll("section.tabs tbody tr")].map((tr) => tr.children[i]?.textContent.trim() ?? "");
})()`);
const hostileFields = async () => {
  const f = {};
  await ev(`document.querySelector('g.node[data-node="0"]').dispatchEvent(new MouseEvent("click", { bubbles: true }))`);
  await sleep(200);
  f.header = await ev(`document.querySelector(".statement-header .first")?.textContent.trim() ?? ""`);
  f.predicates = await json(`[...document.querySelectorAll("section.properties code.sql")].map((c) => c.textContent.trim())`);
  await openTab("Top Ops");
  f.topOpsObject = await json(`(() => {
    const ths = [...document.querySelectorAll("section.tabs thead tr:first-child th")];
    const i = ths.findIndex((th) => th.textContent.replace(/[▲▼]/g, "").trim() === "Object and index");
    const tr = document.querySelector('section.tabs tbody tr[data-node="0"]');
    return i < 0 || !tr ? null : tr.children[i].textContent.trim();
  })()`);
  await openTab("Columns");
  f.aliases = await cellsOf("Alias");
  f.tables = await cellsOf("Table");
  return f;
};

await send("Page.navigate", { url: pageURL });
out.listed = await until("document.querySelectorAll('nav.plans li').length === 2");

// F5: the address no longer holds the token, the page still lists the
// plans. The marker tells the reloaded document from the old one.
const reload = async (ready) => {
  await ev("globalThis.__beforeReload = true");
  await send("Page.reload");
  return await until("!globalThis.__beforeReload && " + ready);
};
out.listedAfterReload = await reload("document.querySelectorAll('nav.plans li').length === 2");
if (!out.listedAfterReload) {
  // Nothing below can run on an empty list: report now.
  console.log(JSON.stringify(out));
  ws.close();
  Deno.exit(0);
}
out.scriptsAtLoad = await ev("document.querySelectorAll('script').length");

for (const name of ["hostile.sqlplan", "row_par16.sqlplan"]) {
  const p = { tabs: [], nodes: 0, links: 0 };
  worst = {};
  out.plans[name] = p;
  p.opened = await ev(`(() => {
    const b = [...document.querySelectorAll("nav.plans .entry")].find((x) => x.querySelector(".name").textContent.trim() === ${JSON.stringify(name)});
    if (!b) return false;
    b.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    return true;
  })()`);
  p.drawn = await until(`document.querySelector("li.current .name")?.textContent.trim() === ${JSON.stringify(name)} && document.querySelectorAll("g.node").length > 0`);
  await look();

  // Icons are drawn only above a zoom level: zoom in until they are.
  for (let i = 0; i < 30 && !(await ev("document.querySelectorAll('g.node image').length > 0")); i++) {
    await clickAll('button[title="Zoom in"]');
    await sleep(50);
  }
  // An SVG image has no naturalWidth: each distinct icon is loaded again as
  // an HTML image, under the same policy, and measured.
  p.icons = await ev(`(async () => {
    const hrefs = [...new Set([...document.querySelectorAll("g.node image")].map((i) => i.getAttribute("href")))];
    const out = {};
    for (const h of hrefs) {
      const img = new Image();
      await new Promise((r) => { img.onload = r; img.onerror = r; img.src = h; });
      out[h] = img.naturalWidth;
    }
    return out;
  })()`);

  // Every node, then every link the selection shows.
  const nodeIds = await json(`[...document.querySelectorAll("g.node")].map((g) => g.dataset.node)`);
  for (const n of nodeIds) {
    await ev(`document.querySelector('g.node[data-node="${n}"]').dispatchEvent(new MouseEvent("click", { bubbles: true }))`);
    await sleep(80);
    await look();
    p.links += await clickAll("button.link");
    await sleep(80);
    await look();
  }
  p.nodes = nodeIds.length;

  // Every tab once, and every link on it.
  const tabs = await json(`[...document.querySelectorAll("button[role=tab]")].map((b) => b.textContent.trim())`);
  for (const t of tabs) {
    if (!(await openTab(t))) continue;
    p.tabs.push(t);
    await sleep(300);
    await look();
    p.links += await clickAll("section.tabs .body button.link");
    await sleep(200);
    await look();
  }
  if (name === "hostile.sqlplan") out.fields = await hostileFields();
  p.injected = { ...worst };
}

// The selection between the diagram and Top Operations, on row_par16.
{
  const sync = {};
  out.sync = sync;
  await openTab("Top Ops");
  await until("document.querySelectorAll('section.tabs tbody tr[data-node]').length > 0");
  await ev(`document.querySelector('g.node[data-node="10"]').dispatchEvent(new MouseEvent("click", { bubbles: true }))`);
  await sleep(300);
  sync.selectedRows = await json(`[...document.querySelectorAll("section.tabs tbody tr.selected")].map((r) => r.dataset.node)`);
  sync.diagramSelected = await json(`[...document.querySelectorAll("g.node.selected")].map((g) => g.dataset.node)`);

  // The other way: a row of another node selects that node in the diagram.
  sync.rowClicked = await ev(`(() => {
    const tr = [...document.querySelectorAll("section.tabs tbody tr[data-node]")].find((r) => r.dataset.node !== "10");
    tr.querySelector("td").dispatchEvent(new MouseEvent("click", { bubbles: true }));
    return tr.dataset.node;
  })()`);
  await sleep(300);
  sync.diagramAfterRow = await json(`[...document.querySelectorAll("g.node.selected")].map((g) => g.dataset.node)`);

  // Sorting on the Node column: ascending, then descending.
  const sortBy = (label) => ev(`(() => {
    const b = [...document.querySelectorAll("section.tabs thead button.sort")].find((x) => x.textContent.trim().replace(/[▲▼]/g, "").trim() === ${JSON.stringify(label)});
    b.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    return true;
  })()`);
  const order = `[...document.querySelectorAll("section.tabs tbody tr[data-node]")].map((r) => Number(r.dataset.node))`;
  const ariaSort = `[...document.querySelectorAll("section.tabs thead th")].find((th) => th.textContent.includes("Node"))?.getAttribute("aria-sort")`;
  sync.before = await json(order);
  await sortBy("Node");
  await sleep(200);
  sync.asc = await json(order);
  sync.ascAria = await ev(ariaSort);
  await sortBy("Node");
  await sleep(200);
  sync.desc = await json(order);
  sync.descAria = await ev(ariaSort);

  // Changing columns: tick a column that is not shown, then untick it.
  const headings = `[...document.querySelectorAll("section.tabs thead tr:first-child th")].map((th) => th.textContent.replace(/[▲▼]/g, "").trim())`;
  sync.columnsBefore = await json(headings);
  await clickAll("section.tabs .chooser > button");
  await sleep(150);
  sync.added = await ev(`(() => {
    const box = [...document.querySelectorAll("section.tabs .chooser .menu label")].find((l) => !l.querySelector("input").checked);
    if (!box) return "";
    const input = box.querySelector("input");
    input.checked = true;
    input.dispatchEvent(new Event("change", { bubbles: true }));
    return box.textContent.replace(" (estimate)", "").trim();
  })()`);
  await sleep(200);
  sync.columnsAdded = await json(headings);
  await ev(`(() => {
    const box = [...document.querySelectorAll("section.tabs .chooser .menu label")].find((l) => l.textContent.replace(" (estimate)", "").trim() === ${JSON.stringify(sync.added)});
    const input = box.querySelector("input");
    input.checked = false;
    input.dispatchEvent(new Event("change", { bubbles: true }));
  })()`);
  await sleep(200);
  sync.columnsRemoved = await json(headings);
  await look();
}

out.csp = await json("globalThis.__csp");
await look();
out.injectedMain = { ...total };

// The query text window of the hostile plan, a page of its own.
await send("Page.navigate", { url: textURL });
const textLoaded = await until("document.body && document.body.textContent.includes('SELECT')");
await sleep(500);
const textShown = await ev("document.body.textContent");
const textScripts = await ev("document.querySelectorAll('script').length");
worst = {};
await look();
// Only buttons known to change nothing: the copy button and the statement
// links. Download is left alone, and a button added later is not clicked
// until it is added here.
await ev(`(() => {
  for (const b of document.querySelectorAll("button")) {
    if (b.textContent.trim() === "Copy" || b.classList.contains("link")) b.dispatchEvent(new MouseEvent("click", { bubbles: true }));
  }
})()`);
await sleep(300);
await look();
out.textWindow = { loaded: textLoaded, text: textShown, csp: await json("globalThis.__csp"), scriptsAtLoad: textScripts, injected: { ...worst } };

out.text = seen;
console.log(JSON.stringify(out));
ws.close();
Deno.exit(0);
