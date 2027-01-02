// The cashbacks dashboard. Plain modules, no build step, no third-party
// code. It talks only to the server that served it, and keeps two things
// in the browser's localStorage: the API token, and the last answer to each
// read, to show when the server cannot be reached.

import { createSaved, createWatch, unreachable } from "./offline.js";

const TOKEN_KEY = "cashbacks.token";
// Inside the Android app the token comes from the app, which holds it (or
// makes one for the server it runs on the phone); nothing is typed here.
const native = window.CashbacksNative || null;
// The app keeps the page clear of the system bars itself, so the page must
// not leave room for them a second time (see --safe-top in app.css).
if (native) document.documentElement.classList.add("native");
const token = () => (native ? native.token() : localStorage.getItem(TOKEN_KEY)) || "";
const main = document.getElementById("main");

// ---------- small helpers ----------

// h builds an element. Text always goes in as text, never as HTML.
function h(tag, props = {}, ...kids) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(props || {})) {
    if (v === false || v == null) continue;
    if (k === "class") el.className = v;
    else if (k.startsWith("on")) el.addEventListener(k.slice(2), v);
    else if (k in el && k !== "list" && k !== "form") el[k] = v;
    else el.setAttribute(k, v === true ? "" : v);
  }
  for (const kid of kids.flat(Infinity)) {
    if (kid == null || kid === false) continue;
    el.append(kid instanceof Node ? kid : document.createTextNode(String(kid)));
  }
  return el;
}

const money = (cents) => {
  const n = Math.abs(cents || 0);
  const s = "$" + Math.floor(n / 100).toLocaleString("en-US") + (n % 100 ? "." + String(n % 100).padStart(2, "0") : "");
  return cents < 0 ? "-" + s : s;
};
const toCents = (s) => Math.round(parseFloat(String(s).replace(/[$,\s]/g, "")) * 100);
const fmtDate = (s) => {
  if (!s) return "";
  const [y, m, d] = s.slice(0, 10).split("-").map(Number);
  return new Date(y, m - 1, d).toLocaleDateString(undefined, { month: "short", day: "numeric", year: "numeric" });
};
const fmtTime = (s) => (s ? new Date(s).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" }) : "");
// An offer whose issuer shows no end date carries the last date there is.
const NO_EXPIRY = "9999-12-31";
const expiryText = (on, live = true) => (on === NO_EXPIRY ? "no end date shown" : `${live ? "expires" : "expired"} ${fmtDate(on)}`);
const daysLeft = (n) => (n < 0 ? "no deadline" : n === 0 ? "today" : n === 1 ? "1 day left" : `${n} days left`);
const words = (s) => String(s || "").replace(/_/g, " ");
// Only web addresses become links; anything else typed into a deal stays text.
const safeLink = (u) => /^https?:\/\//i.test(u || "");
const byId = (items) => Object.fromEntries(items.map((x) => [x.id, x]));
const cardName = (c) => (c ? `${c.nickname || c.product || c.issuer} ··${c.last4}` : "");

let toastTimer;
function toast(message, isError) {
  const el = document.getElementById("toast");
  el.textContent = message;
  el.className = "toast" + (isError ? " error" : "");
  el.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => (el.hidden = true), isError ? 6000 : 2500);
}

// ---------- API ----------

class ApiError extends Error {
  constructor(status, code, message) {
    super(message);
    this.status = status;
    this.code = code;
  }
}

// ---------- without the server ----------
//
// Every read is kept. When the server cannot be reached, reads are answered
// from what was kept and the page says so; nothing is asked of the network
// until the server is looked for again: five minutes later, then after
// twice as long each time, up to an hour (offline.js). Changes are refused
// meanwhile, since there is nowhere to make them.

const saved = createSaved(localStorage);
let offline = false;
const READ_TIMEOUT_MS = 10000;

const watch = createWatch(
  () => fetch("/api/v1/health", { signal: AbortSignal.timeout(READ_TIMEOUT_MS), cache: "no-store" }).then((r) => r.ok),
  () => {
    offline = false;
    native?.serverBack?.();
    showOffline();
    render();
  },
);

function wentOffline() {
  if (!offline) {
    offline = true;
    watch.start();
  }
  showOffline();
}

function showOffline() {
  const bar = document.getElementById("offline");
  bar.hidden = !offline;
  if (!offline) return;
  document.documentElement.style.setProperty("--topbar-height", document.querySelector(".topbar").offsetHeight + "px");
  const at = saved.oldest();
  bar.replaceChildren(
    h("span", { class: "grow" }, "The server cannot be reached. This is saved data" +
      (at ? ` from ${new Date(at).toLocaleString([], { dateStyle: "medium", timeStyle: "short" })}` : "") +
      "; it updates when the server is back."),
    button("Try now", async () => {
      if (!(await watch.now())) toast("Still no answer from the server.", true);
    }, "btn--quiet"));
}

async function api(method, path, body, contentType) {
  const reading = method === "GET";
  if (offline) {
    if (!reading) throw new ApiError(0, "offline", "The server cannot be reached, so nothing can be changed right now.");
    const kept = saved.get(path);
    if (kept) return kept.data;
    throw new ApiError(0, "offline", "The server cannot be reached, and this page was not saved on this device.");
  }
  try {
    const data = await request(method, path, body, contentType);
    if (reading) saved.put(path, data);
    return data;
  } catch (err) {
    if (!reading || !unreachable(err)) {
      if (unreachable(err) && !(err instanceof ApiError)) throw new ApiError(0, "offline", "The server did not answer. Nothing was changed.");
      throw err;
    }
    const kept = saved.get(path);
    if (!kept) throw err instanceof ApiError ? err : new ApiError(0, "offline", "The server cannot be reached.");
    wentOffline();
    return kept.data;
  }
}

async function request(method, path, body, contentType) {
  const headers = { Authorization: "Bearer " + token() };
  let payload;
  if (body !== undefined) {
    headers["Content-Type"] = contentType || "application/json";
    payload = contentType ? body : JSON.stringify(body);
  }
  // A read that gets no answer in ten seconds is given up on; a change is
  // left to finish, since a large file can take longer.
  const resp = await fetch("/api/v1" + path, { method, headers, body: payload, ...(method === "GET" ? { signal: AbortSignal.timeout(READ_TIMEOUT_MS) } : {}) });
  if (resp.status === 204) return null;
  let data = null;
  try {
    data = await resp.json();
  } catch {
    /* not JSON */
  }
  if (!resp.ok) {
    throw new ApiError(resp.status, data?.error?.code || "error", data?.error?.message || `The server answered ${resp.status}`);
  }
  return data;
}
const get = (path) => api("GET", path);

// act runs a change, says how it went, and redraws the page.
async function act(fn, done) {
  try {
    await fn();
    if (done) toast(done);
    await render();
  } catch (err) {
    if (err.status === 401) return render();
    toast(err.message, true);
  }
}

// ---------- forms ----------

// A field is {name, label, type, value, options, required, hint}. Types:
// text, date, number, money (dollars in, cents out), percent (percent in,
// basis points out), x100 (a number in, hundredths out), select, check,
// textarea.
function fieldNode(f) {
  const common = { name: f.name, required: !!f.required };
  let input;
  const v = f.value;
  switch (f.type) {
    case "select":
      input = h("select", common, f.options.map((o) => {
        const [value, label] = Array.isArray(o) ? o : [o, words(o)];
        return h("option", { value, selected: value === (v ?? "") }, label);
      }));
      break;
    case "check":
      return h("label", { class: "field field--check" }, h("input", { type: "checkbox", name: f.name, checked: !!v }), h("span", {}, f.label));
    case "textarea":
      input = h("textarea", { ...common, rows: 3 }, v || "");
      break;
    case "money":
      input = h("input", { ...common, inputMode: "decimal", placeholder: "0.00", value: v ? (v / 100).toFixed(2) : "" });
      break;
    case "percent":
    case "x100":
      input = h("input", { ...common, inputMode: "decimal", value: v ? String(v / 100) : "" });
      break;
    default:
      input = h("input", { ...common, type: f.type || "text", value: v ?? "", list: f.list });
  }
  return h("label", { class: "field" }, h("span", {}, f.label), input, f.hint && h("small", {}, f.hint));
}

function readFields(form, fields) {
  const out = {};
  for (const f of fields) {
    const el = form.elements[f.name];
    if (f.type === "check") out[f.name] = el.checked;
    else if (f.type === "money" || f.type === "percent" || f.type === "x100") out[f.name] = el.value.trim() ? toCents(el.value) : 0;
    else if (f.type === "number") out[f.name] = el.value.trim() ? Number(el.value) : 0;
    else out[f.name] = el.value.trim();
    if (Number.isNaN(out[f.name])) throw new Error(`${f.label} is not a number`);
  }
  return out;
}

// formDialog asks for the fields in a dialog and calls submit with them.
// It stays open, showing the error, until submit succeeds.
function formDialog(title, fields, submit, okLabel = "Save") {
  const problem = h("p", { class: "banner banner--warn", hidden: true });
  const form = h("form", { method: "dialog" }, h("h2", {}, title), problem, fields.map(fieldNode),
    h("div", { class: "dialog-actions" },
      h("button", { class: "btn", type: "button", onclick: () => dlg.close() }, "Cancel"),
      h("button", { class: "btn btn--primary", type: "submit" }, okLabel)));
  const dlg = h("dialog", {}, form);
  form.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    try {
      await submit(readFields(form, fields));
      dlg.close();
      await render();
    } catch (err) {
      problem.textContent = err.message;
      problem.hidden = false;
    }
  });
  dlg.addEventListener("close", () => dlg.remove());
  document.body.append(dlg);
  dlg.showModal();
}

function confirmThen(question, fn, done) {
  const dlg = h("dialog", {}, h("p", {}, question), h("div", { class: "dialog-actions" },
    h("button", { class: "btn", onclick: () => dlg.close() }, "Cancel"),
    h("button", { class: "btn btn--primary", onclick: () => { dlg.close(); act(fn, done); } }, "Yes")));
  dlg.addEventListener("close", () => dlg.remove());
  document.body.append(dlg);
  dlg.showModal();
}

const empty = (text) => h("p", { class: "empty" }, text);
const button = (label, onclick, kind = "") => h("button", { class: "btn " + kind, type: "button", onclick }, label);
const section = (title, ...kids) => [h("h2", {}, title), ...kids];
function table(head, rows) {
  return h("div", { class: "scroll" }, h("table", {},
    h("thead", {}, h("tr", {}, head.map((c) => h("th", { class: c.startsWith("#") ? "num" : "" }, c.replace(/^#/, ""))))),
    h("tbody", {}, rows.map((r) => h("tr", {}, r.map((c, i) => h("td", { class: head[i]?.startsWith("#") ? "num" : "" }, c)))))));
}

// ---------- Queue ----------

const kindChip = { offer: "Offer", offer_pick: "Pick a card", capture_stale: "Stale", credit: "Credit", bonus_goal: "Bonus",
  rotation: "Rotation", certificate: "Certificate", fee_renewal: "Annual fee", deal: "Deal", unposted: "Not posted" };

async function queueView() {
  const [summary, items, cards] = await Promise.all([get("/summary"), get("/queue"), get("/cards")]);
  const cardOf = byId(cards);
  const tiles = h("div", { class: "tiles" },
    h("div", { class: "card tile" + (summary.at_risk_week_cents > 0 ? " alert" : "") },
      h("div", { class: "big" }, money(summary.at_risk_week_cents)), h("div", { class: "muted" }, "at risk this week")),
    h("div", { class: "card tile" }, h("div", { class: "big" }, summary.items_week), h("div", { class: "muted" }, "due this week")),
    h("div", { class: "card tile" }, h("div", { class: "big" }, summary.stale_cards), h("div", { class: "muted" }, "cards to re-read")));

  const list = items.map((it) => {
    const id = it.ref.slice(it.ref.indexOf(":") + 1);
    const urgent = it.days_left >= 0 && it.days_left <= 2;
    const actions = [];
    if (it.kind === "offer" && it.action.startsWith("Add")) actions.push(h("a", { class: "btn", href: "#/offers" }, "Open offers"));
    else if (it.kind === "offer") actions.push(button("Mark used", () => act(() => api("POST", `/offers/${id}/used`), "Marked used"), "btn--primary"));
    if (it.kind === "offer_pick") actions.push(button("Add it to this card", () => act(() => api("POST", `/offers/${id}/pick`), "Picked")));
    if (it.kind === "credit") actions.push(h("a", { class: "btn", href: "#/credits" }, "Open credits"));
    if (it.kind === "unposted") {
      actions.push(button("Dismiss", () => act(() => api("POST", `/expectations/${id}/resolve`, { status: "dismissed" }), "Dismissed")));
      actions.push(h("a", { class: "btn", href: "#/more/proof" }, "Match by hand"));
    }
    if (it.kind === "fee_renewal") actions.push(h("a", { class: "btn", href: "#/cards" }, "See the card's year"));
    return h("article", { class: "card" },
      h("div", { class: "row" },
        h("div", { class: "grow stack" },
          h("div", { class: "title" }, it.title),
          h("div", { class: "muted" }, it.action),
          it.note && h("div", { class: "muted" }, it.note),
          h("div", {}, h("span", { class: "chip" }, kindChip[it.kind] || words(it.kind)), " ",
            it.kind !== "capture_stale" && h("span", { class: "chip " + (urgent ? "chip--danger" : it.days_left <= 7 && it.days_left >= 0 ? "chip--warn" : "") }, daysLeft(it.days_left)), " ",
            it.card && h("span", { class: "muted" }, cardName(cardOf[it.card])),
            it.safe_by && h("span", { class: "muted" }, ` · act by ${fmtDate(it.safe_by)}`))),
        h("div", { class: "amount" }, it.valued ? money(it.at_risk_cents) : "")),
      actions.length > 0 && h("div", { class: "actions" }, actions));
  });
  return [h("h1", {}, "Queue"), tiles,
    items.length ? list : empty("Nothing to act on. Read your offers pages with the extension to fill this in.")];
}

// ---------- Offers ----------

const offerFilter = { q: "", status: "available,added", card: "", wanted: false, held: false, archived: false };

function rewardText(r) {
  switch (r.kind) {
    case "fixed_back": return r.amount_cents ? money(r.amount_cents) + " back" : "Cash back";
    case "percent_back": return r.rate_bp / 100 + "% back" + (r.max_reward_cents ? `, up to ${money(r.max_reward_cents)}` : "");
    case "fixed_points": return r.points.toLocaleString() + " points";
    case "points_per_dollar": return `+${r.points} points per $1`;
  }
  return "";
}

async function offersView() {
  const params = new URLSearchParams();
  if (offerFilter.q) params.set("q", offerFilter.q);
  if (offerFilter.status) params.set("status", offerFilter.status);
  if (offerFilter.card) params.set("card", offerFilter.card);
  if (offerFilter.wanted) params.set("wanted", "1");
  if (offerFilter.held) params.set("held", "1");
  if (offerFilter.archived) params.set("archived", "1");
  const [offers, cards] = await Promise.all([get("/offers?" + params), get("/cards")]);
  const cardOf = byId(cards);
  const set = (key, value) => { offerFilter[key] = value; render(); };

  const search = h("input", { type: "search", placeholder: "Search stores and offers", value: offerFilter.q, "aria-label": "Search offers",
    onchange: (e) => set("q", e.target.value) });
  const filters = h("div", { class: "filters" }, search,
    h("select", { "aria-label": "Status", onchange: (e) => set("status", e.target.value) },
      [["available,added", "Live"], ["available", "Not added"], ["added", "Added"], ["used", "Used"], ["expired,gone", "Expired or gone"], ["", "All"]]
        .map(([v, l]) => h("option", { value: v, selected: v === offerFilter.status }, l))),
    h("select", { "aria-label": "Card", onchange: (e) => set("card", e.target.value) },
      h("option", { value: "" }, "All cards"), cards.map((c) => h("option", { value: c.id, selected: c.id === offerFilter.card }, cardName(c)))),
    h("div", { class: "checks" },
      h("label", {}, h("input", { type: "checkbox", checked: offerFilter.wanted, onchange: (e) => set("wanted", e.target.checked) }), " Starred or watched"),
      h("label", {}, h("input", { type: "checkbox", checked: offerFilter.held, onchange: (e) => set("held", e.target.checked) }), " Waiting for a pick"),
      h("label", {}, h("input", { type: "checkbox", checked: offerFilter.archived, onchange: (e) => set("archived", e.target.checked) }), " Archived")));

  const list = offers.map((o) => {
    const live = o.status === "available" || o.status === "added";
    const actions = [];
    if (o.status === "added") actions.push(button("Mark used", () => act(() => api("POST", `/offers/${o.id}/used`), "Marked used"), "btn--primary"));
    if (o.status === "used") actions.push(button("Not used after all", () => act(() => api("DELETE", `/offers/${o.id}/used`), "Mark removed")));
    if (o.status === "available" && o.hold !== "none" && !o.picked) {
      actions.push(button("Add it to this card", () => act(() => api("POST", `/offers/${o.id}/pick`), "Picked; the extension adds it on its next read")));
    }
    actions.push(button("History", () => showHistory(o), "btn--quiet"));
    actions.push(o.archived
      ? button("Bring back", () => act(() => api("DELETE", `/offers/${o.id}/archive`), "Back in your offers"))
      : button("Archive", () => act(() => api("PUT", `/offers/${o.id}/archive`), "Archived. Tick Archived above to find it again"), "btn--quiet"));
    return h("article", { class: "card" },
      h("div", { class: "row" },
        h("div", { class: "grow stack" },
          h("div", { class: "title" }, o.merchant_name),
          h("div", {}, o.title),
          h("div", {}, h("span", { class: "chip " + (o.status === "added" ? "chip--primary" : o.status === "used" ? "chip--good" : "") }, words(o.status)), " ",
            o.hold !== "none" && h("span", { class: "chip chip--warn" }, o.picked ? "picked" : "held: one card only"), " ",
            h("span", { class: "muted" }, `${cardName(cardOf[o.card])} · ${expiryText(o.expires, live)}`))),
        h("div", { class: "stack" }, h("div", { class: "amount" }, rewardText(o.reward)),
          h("button", { class: "btn btn--quiet star", type: "button", "aria-pressed": String(o.starred), "aria-label": o.starred ? "Remove star" : "Star this offer",
            onclick: () => act(() => api(o.starred ? "DELETE" : "PUT", `/offers/${o.id}/star`)) }, o.starred ? "★" : "☆"))),
      h("div", { class: "actions" }, actions));
  });

  const add = h("button", { class: "fab", type: "button", "aria-label": "Add an offer by hand", onclick: () => {
    if (!cards.length) return toast("Add a card first, under Cards", true);
    formDialog("Add an offer by hand", [
      { name: "card", label: "Card", type: "select", options: cards.map((c) => [c.id, cardName(c)]), value: cards[0].id },
      { name: "merchant_name", label: "Store", required: true },
      { name: "title", label: "Offer", hint: "As the issuer words it" },
      { name: "kind", label: "Pays", type: "select", value: "fixed_back",
        options: [["fixed_back", "A fixed amount back"], ["percent_back", "A percent back"], ["fixed_points", "A lump of points"], ["points_per_dollar", "Extra points per dollar"]] },
      { name: "amount", label: "Amount back", type: "money", hint: "For a fixed amount" },
      { name: "rate", label: "Percent back", type: "percent" },
      { name: "points", label: "Points", type: "number" },
      { name: "program", label: "Points program" },
      { name: "min_spend", label: "Minimum spend", type: "money" },
      { name: "max_reward", label: "Most it pays", type: "money", hint: "For a percent offer" },
      { name: "expires", label: "Expires", type: "date", required: true },
      { name: "added", label: "It is already on the card", type: "check", value: true },
    ], (v) => api("POST", "/offers", { card: v.card, merchant_name: v.merchant_name, title: v.title, expires: v.expires, added: v.added,
      reward: { kind: v.kind, amount_cents: v.amount, rate_bp: v.rate, points: v.points, program: v.program, min_spend_cents: v.min_spend, max_reward_cents: v.max_reward } }), "Add");
  } }, "+");
  return [h("h1", {}, "Offers"), filters, offers.length ? list : empty(offerFilter.archived ? "Nothing is archived." : "No offers match."), add];
}

async function showHistory(o) {
  try {
    const events = await get(`/offers/${o.id}/history`);
    const dlg = h("dialog", {}, h("h2", {}, o.merchant_name), o.terms && h("p", { class: "muted" }, o.terms),
      table(["When", "What", "Now"], events.map((e) => [fmtTime(e.at), words(e.event) + (e.note ? ` (${e.note})` : ""), words(e.to)])),
      h("div", { class: "dialog-actions" }, button("Close", () => dlg.close())));
    dlg.addEventListener("close", () => dlg.remove());
    document.body.append(dlg);
    dlg.showModal();
  } catch (err) {
    toast(err.message, true);
  }
}

// ---------- Credits ----------

const stateChip = { unused: "chip--warn", partly_used: "chip--warn", used: "chip--good", expired: "", upcoming: "" };

async function creditsView() {
  const [credits, dated, cards] = await Promise.all([get("/credits"), get("/dated"), get("/cards")]);
  const cardOf = byId(cards);
  const groups = new Map();
  for (const c of credits) groups.set(c.card, [...(groups.get(c.card) || []), c]);

  const creditCards = [...groups].map(([cardId, list]) => [
    h("h2", {}, cardName(cardOf[cardId])),
    list.map((c) => h("article", { class: "card stack" },
      h("div", { class: "row" },
        h("div", { class: "grow" }, h("div", { class: "title" }, c.rule.name), h("div", { class: "muted" }, c.rule.qualifies)),
        h("div", { class: "amount" }, `${money(c.used_cents)} of ${money(c.rule.amount_cents)}`)),
      h("progress", { max: c.rule.amount_cents || 1, value: c.used_cents, "aria-label": `${c.rule.name} used` }),
      h("div", {}, h("span", { class: "chip " + stateChip[c.state] }, words(c.state)), " ",
        c.rule.enrollment && !c.enrolled && h("span", { class: "chip chip--danger" }, "not enrolled"), " ",
        h("span", { class: "muted" }, `${words(c.rule.cycle)} · ${fmtDate(c.window.start)} to ${fmtDate(c.window.end)} · act by ${fmtDate(c.window.safe_by)}`)),
      // The latest use, when it is not one of this window's listed below.
      !(c.uses || []).length && h("div", { class: "muted" }, c.last_use
        ? `Last used ${fmtDate(c.last_use.used_on)} · ${money(c.last_use.amount_cents)}${c.last_use.note ? " · " + c.last_use.note : ""}`
        : "No use on record"),
      (c.uses || []).map((u) => h("div", { class: "row muted" }, h("span", { class: "grow" }, `${fmtDate(u.used_on)} · ${money(u.amount_cents)}${u.note ? " · " + u.note : ""}`),
        button("Undo", () => act(() => api("DELETE", `/credits/uses/${u.id}`), "Use removed"), "btn--quiet"))),
      h("div", { class: "actions" },
        c.remaining_cents > 0 && button("Record a use", () => formDialog(`Use ${c.rule.name}`, [
          { name: "amount_cents", label: "Amount", type: "money", value: c.remaining_cents, required: true },
          { name: "used_on", label: "Date", type: "date", value: new Date().toLocaleDateString("en-CA") },
          { name: "note", label: "Note" },
        ], (v) => api("POST", "/credits/uses", { rule: c.rule.id, card: c.card, ...v }), "Record"), "btn--primary"),
        c.rule.enrollment && button(c.enrolled ? "Mark not enrolled" : "Mark enrolled",
          () => act(() => api("PUT", "/credits/enrollment", { rule: c.rule.id, card: c.card, enrolled: !c.enrolled })))))),
  ]);

  const datedList = dated.map((d) => h("article", { class: "card stack" },
    h("div", { class: "row" },
      h("div", { class: "grow" }, h("div", { class: "title" }, d.title), h("div", { class: "muted" }, d.note)),
      h("div", { class: "amount" }, d.value_cents ? money(d.value_cents) : "")),
    d.target_cents > 0 && h("progress", { max: d.target_cents, value: d.progress_cents, "aria-label": "Spend so far" }),
    h("div", {}, h("span", { class: "chip" }, words(d.kind)), " ", d.done_at && h("span", { class: "chip chip--good" }, "done"), " ",
      h("span", { class: "muted" }, `${d.card ? cardName(cardOf[d.card]) + " · " : ""}by ${fmtDate(d.deadline)}` +
        (d.target_cents ? ` · ${money(d.progress_cents)} of ${money(d.target_cents)} spent` : ""))),
    h("div", { class: "actions" },
      button(d.done_at ? "Not done" : "Done", () => act(() => api(d.done_at ? "DELETE" : "PUT", `/dated/${d.id}/done`))),
      button("Edit", () => datedDialog(cards, d)),
      button("Delete", () => confirmThen(`Delete "${d.title}"?`, () => api("DELETE", `/dated/${d.id}`), "Deleted"), "btn--danger"))));

  return [h("h1", {}, "Credits"),
    credits.length ? creditCards : empty("No credits yet. Set each card's product under Cards, then add that product's credits under More → Catalog."),
    ...section("Bonuses, rotations and certificates", datedList.length ? datedList : empty("Nothing with a date yet."),
      h("div", { class: "actions" }, button("Add one", () => datedDialog(cards), "btn--primary")))];
}

function datedDialog(cards, d = {}) {
  formDialog(d.id ? "Edit" : "Add a dated item", [
    { name: "kind", label: "Kind", type: "select", value: d.kind || "bonus_goal",
      options: [["bonus_goal", "Sign-up bonus spend goal"], ["rotation", "Rotating category"], ["certificate", "Certificate or award"]] },
    { name: "title", label: "Title", value: d.title, required: true },
    { name: "card", label: "Card", type: "select", value: d.card || "", options: [["", "No card"], ...cards.map((c) => [c.id, cardName(c)])] },
    { name: "value_cents", label: "Worth", type: "money", value: d.value_cents },
    { name: "target_cents", label: "Spend needed", type: "money", value: d.target_cents, hint: "For a bonus goal" },
    { name: "progress_cents", label: "Spent so far", type: "money", value: d.progress_cents },
    { name: "starts", label: "Starts", type: "date", value: d.starts },
    { name: "deadline", label: "Deadline", type: "date", value: d.deadline, required: true },
    { name: "safe_days", label: "Days of margin", type: "number", value: d.safe_days || 0 },
    { name: "note", label: "Note", value: d.note },
  ], (v) => {
    if (!v.starts) delete v.starts;
    if (!v.card) delete v.card;
    return api("POST", "/dated", { ...v, id: d.id || "" });
  });
}

// ---------- Advise ----------

const adviceQuery = { merchant: "", category: "", amount: 10000, result: null };
const layerName = { earn: "Card earn", card_offer: "Card offer", credit: "Credit", portal_cash: "Cashback portal", portal_points: "Points portal",
  gift_card: "Gift card", promo_code: "Promo code", coupon: "Coupon" };

function optionNode(o, best) {
  // Reasons that start with an amount repeat the table above.
  const notes = o.reasons.filter((r) => !r.startsWith("$"));
  return h("article", { class: "card stack" },
    h("div", { class: "row" },
      h("div", { class: "grow title" }, cardName(o.card), " ", best && h("span", { class: "chip chip--primary" }, "best")),
      h("div", { class: "amount" }, money(o.return_cents))),
    o.unconfirmed && h("div", {}, h("span", { class: "chip chip--warn" }, "stack not confirmed"), " ",
      h("span", { class: "muted" }, `${money(o.confirmed_return_cents)} if the layers do not combine`)),
    table(["Layer", "What", "#Value"], o.layers.map((l) => [layerName[l.kind] || words(l.kind), l.note, money(l.value_cents)])),
    notes.length > 0 && h("div", { class: "muted" }, notes.join(" · ")));
}

async function adviseView() {
  const [merchants, plan] = await Promise.all([get("/merchants"), get("/plan")]);
  const merchantOf = byId(merchants);
  const categories = [...new Set(merchants.map((m) => m.category).filter(Boolean))].sort();

  const form = h("form", { class: "card", onsubmit: async (ev) => {
    ev.preventDefault();
    adviceQuery.merchant = form.elements.merchant.value;
    adviceQuery.category = form.elements.category.value.trim();
    adviceQuery.amount = toCents(form.elements.amount.value) || 0;
    if (!adviceQuery.merchant && !adviceQuery.category) return toast("Pick a store or type a category", true);
    const q = new URLSearchParams();
    if (adviceQuery.merchant) q.set("merchant", adviceQuery.merchant);
    else q.set("category", adviceQuery.category);
    if (adviceQuery.amount) q.set("amount_cents", adviceQuery.amount);
    await act(async () => { adviceQuery.result = await get("/advice?" + q); });
  } },
    fieldNode({ name: "merchant", label: "Store", type: "select", value: adviceQuery.merchant,
      options: [["", "Any store (use the category)"], ...merchants.map((m) => [m.id, m.name])] }),
    fieldNode({ name: "category", label: "Or a category", value: adviceQuery.category, list: "categories", hint: "Such as dining, groceries, travel" }),
    h("datalist", { id: "categories" }, categories.map((c) => h("option", { value: c }))),
    fieldNode({ name: "amount", label: "Purchase amount", type: "money", value: adviceQuery.amount }),
    h("div", { class: "actions" }, h("button", { class: "btn btn--primary", type: "submit" }, "Which card?")));

  const r = adviceQuery.result;
  const result = r && [
    h("h2", {}, r.merchant ? `At ${r.merchant.name}` : `For ${adviceQuery.category}`),
    r.options.length ? r.options.map((o, i) => optionNode(o, i === 0)) : empty("No open card earns here yet. Add earn rates under More → Catalog."),
    r.offers.length > 0 && section("Offers here", r.offers.map((o) => h("div", { class: "card row" },
      h("div", { class: "grow" }, h("div", { class: "title" }, o.title), h("div", { class: "muted" }, `${o.card_nickname} ··${o.card_last4} · ${expiryText(o.expires)}`)),
      h("span", { class: "chip " + (o.status === "added" ? "chip--primary" : "chip--warn") }, o.status === "added" ? "added" : "not added")))),
    r.deals.length > 0 && section("Deals here", r.deals.map((d) => h("div", { class: "card row" },
      h("div", { class: "grow" }, h("div", { class: "title" }, `${layerName[d.kind]}: ${d.source}`), h("div", { class: "muted" }, d.note + (d.ends ? ` · until ${fmtDate(d.ends)}` : ""))),
      safeLink(d.url) && h("a", { class: "btn", href: d.url, target: "_blank", rel: "noopener noreferrer" }, "Open")))),
    safeLink(r.portal_link) && h("p", {}, h("a", { class: "btn", href: r.portal_link, target: "_blank", rel: "noopener noreferrer" }, "Compare portal rates for this store")),
  ];

  const planList = plan.map((p) => h("article", { class: "card" },
    h("div", { class: "row" },
      h("div", { class: "grow stack" },
        h("div", { class: "title" }, merchantOf[p.purchase.merchant]?.name || p.purchase.category || "Purchase", p.purchase.note ? ` · ${p.purchase.note}` : ""),
        h("div", { class: "muted" }, p.best ? `Use ${cardName(p.best.card)}: ${p.best.layers.map((l) => layerName[l.kind]).join(" + ")}` : "No card earns here yet")),
      h("div", { class: "stack" }, h("div", { class: "amount" }, money(p.purchase.amount_cents)), p.best && h("div", { class: "muted" }, `${money(p.best.return_cents)} back`))),
    h("div", { class: "actions" },
      button("Bought", () => act(() => api("DELETE", `/purchases/${p.purchase.id}?done=1`), "Done")),
      button("Remove", () => act(() => api("DELETE", `/purchases/${p.purchase.id}`)), "btn--quiet"))));

  return [h("h1", {}, "Which card"), form, result,
    ...section("This week's plan", h("p", { class: "muted" }, "Each offer and credit is spent once, on the purchase where it is worth most."),
      planList.length ? planList : empty("No planned purchases."),
      h("div", { class: "actions" }, button("Plan a purchase", () => formDialog("Plan a purchase", [
        { name: "merchant", label: "Store", type: "select", options: [["", "No store (use the category)"], ...merchants.map((m) => [m.id, m.name])] },
        { name: "category", label: "Category" },
        { name: "amount_cents", label: "Amount", type: "money", required: true },
        { name: "note", label: "Note" },
      ], (v) => { if (!v.merchant) delete v.merchant; return api("POST", "/purchases", v); }, "Add"), "btn--primary")))];
}

// ---------- Cards ----------

const scopeText = { unknown: "an offer goes on one card only (not confirmed)", one_card: "an offer goes on one card only", per_card: "an offer goes on every card that shows it" };

const yearBasis = {
  opened: "counted from the open date",
  fee: "counted from the first annual fee on a statement; enter the open date to make it exact",
  calendar: "the calendar year: there is no open date, and no statement shows an annual fee yet",
};

// yearNode is where a card's membership year stands: its dates, the annual
// fee as it posted and when it is due again, each credit's use and renewal,
// and what is coming up.
function yearNode(y) {
  const fee = y.fee;
  const feeParts = [];
  if (fee.posted) feeParts.push(`${money(fee.posted.amount_cents)} posted ${fmtDate(fee.posted.posted_on)}`);
  else if (fee.amount_cents) feeParts.push("not on a statement yet");
  if (fee.due) {
    feeParts.push(fee.overdue ? `was expected ${fmtDate(fee.due)}` : `next ${fee.due_basis === "posted" ? "about" : "on the anniversary,"} ${fmtDate(fee.due)}`);
  }
  const credits = y.credits.map((c) => {
    const cur = c.current;
    return [c.rule.name,
      cur ? h("span", { class: "chip " + stateChip[cur.state] }, words(cur.state)) : h("span", { class: "chip" }, "needs the open date"),
      cur ? `${money(cur.used_cents)} of ${money(c.rule.amount_cents)}` : money(c.rule.amount_cents),
      cur && cur.remaining_cents > 0 ? fmtDate(cur.window.safe_by) : "",
      fmtDate(c.renews)];
  });
  return [
    h("div", {}, h("div", { class: "title" }, `Member year ${fmtDate(y.start)} to ${fmtDate(y.end)}`),
      h("div", { class: "muted" }, yearBasis[y.basis])),
    (fee.amount_cents > 0 || fee.posted) && h("div", {}, "Annual fee: ", feeParts.join(" · "), " ",
      fee.overdue && h("span", { class: "chip chip--warn" }, "import a newer statement")),
    credits.length > 0 && table(["Credit", "This window", "#Used", "Use by", "Renews"], credits),
    y.events.length > 0 && h("details", {}, h("summary", {}, `Coming up (${y.events.length})`),
      table(["When", "What", "#Amount"], y.events.map((e) => [fmtDate(e.on), e.title, e.amount_cents ? money(e.amount_cents) : ""]))),
  ];
}

async function cardsView() {
  const [cards, issuers, value, years, rules, rates, standard] = await Promise.all(
    [get("/cards"), get("/issuers"), get("/value"), get("/years"), get("/credit-rules"), get("/earn-rates"), get("/products")]);
  // A card's product is picked, not typed: from the standard products that
  // ship with the server, and from whatever else the catalog names. The
  // server picks it from the card's name where it can; this is where the
  // owner disagrees.
  const standardOf = Object.fromEntries(standard.products.map((p) => [p.name, p]));
  const products = [...new Set([...standard.products.map((p) => p.name), ...[...rules, ...rates].map((r) => r.product)].filter(Boolean))]
    .sort((a, b) => a.localeCompare(b));
  const productField = (c) => {
    // The card's own bank first; every other product after it.
    const mine = products.filter((p) => c.issuer && standardOf[p]?.issuer === c.issuer);
    const rest = products.filter((p) => !mine.includes(p));
    const options = [["", "Not set"], ...[...mine, ...rest].map((p) => [p, p])];
    if (c.product && !products.includes(c.product)) options.push([c.product, `${c.product} (not in the catalog)`]);
    return { name: "product", label: "Product", type: "select", value: c.product || "", options,
      hint: c.product_by === "match"
        ? "Picked from the card's name. Change it if it is wrong; your choice is kept"
        : "Brings the product's credits, earn rates and, where none is set, its annual fee" };
  };
  const feeText = (c) => {
    if (c.annual_fee_cents) return money(c.annual_fee_cents) + " fee";
    return standardOf[c.product] && standardOf[c.product].annual_fee_cents === 0 ? "No annual fee" : "Fee not set";
  };
  const issuerOf = byId(issuers);
  const valueOf = Object.fromEntries(value.map((v) => [v.card.id, v.years]));
  const yearOf = Object.fromEntries(years.map((y) => [y.card.id, y]));

  const cardFields = (c = {}) => [
    { name: "nickname", label: "Nickname", value: c.nickname, required: true },
    productField(c),
    { name: "owner", label: "Owner", value: c.owner || "me" },
    { name: "opened_on", label: "Opened on", type: "date", value: c.opened_on,
      hint: "Without it, the member year is counted from the first annual fee on a statement" },
    { name: "annual_fee_cents", label: "Annual fee", type: "money", value: c.annual_fee_cents,
      hint: "Left empty, it comes from the product, or from the fee on an imported statement" },
    { name: "closed_on", label: "Closed on", type: "date", value: c.closed_on },
    { name: "downgrade_note", label: "Downgrade path", value: c.downgrade_note, hint: "What it can be changed to with no fee" },
  ];
  const clean = (v) => { for (const k of ["opened_on", "closed_on"]) if (!v[k]) delete v[k]; return v; };

  const list = cards.map((c) => {
    const years = valueOf[c.id] || [];
    return h("article", { class: "card stack" },
      h("div", { class: "row" },
        h("div", { class: "grow" }, h("div", { class: "title" }, cardName(c)),
          h("div", { class: "muted" }, [issuerOf[c.issuer]?.name, c.product, c.owner, c.opened_on && `opened ${fmtDate(c.opened_on)}`].filter(Boolean).join(" · "))),
        h("div", { class: "stack" }, h("div", { class: "amount" }, feeText(c)),
          c.closed_on && h("span", { class: "chip" }, "closed"))),
      yearOf[c.id] && yearNode(yearOf[c.id]),
      years.length > 0 && table(["Year from", "#Confirmed", "#Claimed", "#Fee", "#Net"], years.map((y) => [
        fmtDate(y.start), money(y.confirmed_cents), money(y.claimed_cents), money(y.fee_cents),
        h("span", { class: "chip " + (y.net_cents >= 0 ? "chip--good" : "chip--warn") }, money(y.net_cents))])),
      c.downgrade_note && h("div", { class: "muted" }, `Downgrade path: ${c.downgrade_note}`),
      h("div", { class: "actions" }, button("Edit", () => formDialog(`Edit ${cardName(c)}`, cardFields(c), (v) => api("PATCH", `/cards/${c.id}`, clean(v))))));
  });

  const issuerList = issuers.map((i) => h("article", { class: "card stack" },
    h("div", { class: "row" }, h("div", { class: "grow title" }, i.name),
      h("span", { class: "chip " + (i.auto_add ? "chip--primary" : "") }, i.auto_add ? "auto-add on" : "auto-add off")),
    h("div", { class: "muted" }, `${i.captures ? "Read by the extension" : "Manual entry"} · ${scopeText[i.offer_scope]} · stale after ${i.stale_after_days} days`),
    h("div", { class: "actions" }, button("Change", () => formDialog(i.name, [
      { name: "auto_add", label: "Let the extension add offers to cards of this issuer", type: "check", value: i.auto_add },
      { name: "offer_scope", label: "An offer can be added on", type: "select", value: i.offer_scope,
        options: [["unknown", "Not sure (treat as one card only)"], ["one_card", "One card only"], ["per_card", "Every card that shows it"]] },
      { name: "stale_after_days", label: "Remind to re-read after (days)", type: "number", value: i.stale_after_days },
    ], (v) => api("PATCH", `/issuers/${i.id}`, v))))));

  return [h("h1", {}, "Cards"),
    h("p", { class: "muted" }, "Each card shows its member year, its annual fee and its credits as your statements show them: import one under More → Statements. Confirmed is what posted on a statement. Claimed is what you marked used and has not posted yet."),
    cards.length ? list : empty("No cards yet. The extension registers a card the first time it reads its offers page."),
    h("div", { class: "actions" }, button("Add a card by hand", () => formDialog("Add a card", [
      { name: "issuer", label: "Issuer", type: "select", options: issuers.map((i) => [i.id, i.name]), value: issuers[0]?.id },
      { name: "last4", label: "Last four digits", required: true, hint: "Only the last four. Never a full card number." },
      ...cardFields(),
    ], (v) => api("POST", "/cards", clean(v)), "Add"), "btn--primary")),
    ...section("Issuers", issuerList,
      h("div", { class: "actions" }, button("Add an issuer", () => formDialog("Add an issuer", [
        { name: "id", label: "Short id", required: true, hint: "Lower case letters, such as citi" },
        { name: "name", label: "Name", required: true },
      ], (v) => api("POST", "/issuers", v), "Add"))))];
}

// ---------- More ----------

const moreSections = [
  ["merchants", "Stores", "Watchlist, categories, site addresses and merging duplicates"],
  ["catalog", "Catalog", "Credits, earn rates, point values, deals and stacking rules"],
  ["proof", "Statements", "Import transactions, map feed accounts, settle expected credits"],
  ["places", "Places", "Saved store locations for arrival notifications"],
  ["log", "Add log", "Every offer the extension added or tried to add"],
  ["settings", "Settings", "Alerts, digest, margins and this browser's token"],
];

async function moreView(sub) {
  if (!sub) {
    return [h("h1", {}, "More"), h("ul", { class: "menu" }, moreSections.map(([id, title, text]) =>
      h("li", {}, h("a", { class: "card", href: `#/more/${id}` }, h("div", { class: "title" }, title), h("div", { class: "muted" }, text)))))];
  }
  const view = { merchants: merchantsView, catalog: catalogView, proof: proofView, places: placesView, log: logView, settings: settingsView }[sub];
  const back = h("p", {}, h("a", { class: "btn btn--quiet", href: "#/more" }, "← More"));
  return [back, ...(view ? await view() : [empty("No such page.")])];
}

async function merchantsView() {
  const merchants = await get("/merchants");
  const list = merchants.map((m) => h("article", { class: "card stack" },
    h("div", { class: "row" },
      h("div", { class: "grow" }, h("div", { class: "title" }, m.name),
        h("div", { class: "muted" }, [m.category || "no category", (m.domains || []).join(", "), !m.confirmed && "made from an offer"].filter(Boolean).join(" · "))),
      h("button", { class: "btn btn--quiet star", type: "button", "aria-pressed": String(m.watch), "aria-label": m.watch ? "Stop watching" : "Watch this store",
        onclick: () => act(() => api("PATCH", `/merchants/${m.id}`, { watch: !m.watch })) }, m.watch ? "★" : "☆")),
    h("div", { class: "actions" },
      button("Edit", () => formDialog(m.name, [
        { name: "name", label: "Name", value: m.name, required: true },
        { name: "category", label: "Category", value: m.category, hint: "Such as dining, groceries, travel" },
        { name: "domains", label: "Site addresses", value: (m.domains || []).join(", "), hint: "Comma separated, such as example.com" },
      ], (v) => api("PATCH", `/merchants/${m.id}`, { ...v, domains: v.domains.split(",").map((s) => s.trim()).filter(Boolean) }))),
      merchants.length > 1 && button("Merge into…", () => formDialog(`Merge ${m.name} into`, [
        { name: "into", label: "Keep this store", type: "select", options: merchants.filter((x) => x.id !== m.id).map((x) => [x.id, x.name]) },
      ], (v) => api("POST", `/merchants/${m.id}/merge`, v), "Merge")))));
  return [h("h1", {}, "Stores"), h("p", { class: "muted" }, "A starred store is on the watchlist: its offers always enter the queue."),
    merchants.length ? list : empty("Stores appear as offers are read.")];
}

async function catalogView() {
  const [rules, rates, values, deals, layers, merchants] = await Promise.all(
    ["/credit-rules", "/earn-rates", "/point-values", "/deals", "/layer-rules", "/merchants"].map(get));
  const merchantOf = byId(merchants);
  const del = (path, what) => button("Delete", () => confirmThen(`Delete ${what}?`, () => api("DELETE", path), "Deleted"), "btn--quiet btn--danger");
  const kinds = Object.entries(layerName);

  const importFile = h("input", { type: "file", accept: "application/json,.json", hidden: true, onchange: async (e) => {
    const file = e.target.files[0];
    if (file) await act(async () => { await api("POST", "/catalog", await file.text(), "application/json"); }, "Catalog imported");
  } });
  const exportIt = async () => {
    try {
      const text = JSON.stringify(await get("/catalog"), null, 2);
      // A web view cannot download a blob; the app saves the file instead.
      if (native) return native.saveFile("cashbacks-catalog.json", text);
      const blob = new Blob([text], { type: "application/json" });
      const a = h("a", { href: URL.createObjectURL(blob), download: "cashbacks-catalog.json" });
      a.click();
      URL.revokeObjectURL(a.href);
    } catch (err) { toast(err.message, true); }
  };

  return [h("h1", {}, "Catalog"),
    h("p", { class: "muted" }, "What your card products earn and credit. It is your own data: nothing ships with the app. A catalog file holds no card or account."),
    h("div", { class: "actions" }, button("Export to a file", exportIt), button("Import a file", () => importFile.click()), importFile),

    ...section("Credits", table(["Product", "Credit", "#Amount", "Cycle", "On a statement", ""], rules.map((r) => [r.product, r.name, money(r.amount_cents),
      `${words(r.cycle)}, ${r.basis}`, r.statement_text, del(`/credit-rules/${r.id}`, r.name)])),
      h("div", { class: "actions" }, button("Add a credit", () => formDialog("Add a credit", [
        { name: "product", label: "Card product", required: true },
        { name: "name", label: "Credit name", required: true },
        { name: "amount_cents", label: "Amount per window", type: "money", required: true },
        { name: "cycle", label: "Renews", type: "select", value: "monthly", options: ["monthly", "quarterly", "semiannual", "annual"] },
        { name: "basis", label: "Windows count from", type: "select", value: "calendar", options: [["calendar", "The calendar"], ["anniversary", "The card's open date"]] },
        { name: "enrollment", label: "Needs enrollment before it pays", type: "check" },
        { name: "qualifies", label: "What qualifies" },
        { name: "merchant", label: "Only at this store", type: "select", options: [["", "Any store"], ...merchants.map((m) => [m.id, m.name])] },
        { name: "category", label: "Only in this category" },
        { name: "safe_days", label: "Days of margin before the window ends", type: "number", value: 3 },
        { name: "statement_text", label: "How it reads on a statement", hint: "Words the posted credit's description holds, such as travel credit. A credit that holds them is recorded as used with no check-off. Leave empty to check it off by hand." },
      ], (v) => { if (!v.merchant) delete v.merchant; return api("POST", "/credit-rules", { ...v, every_n: 1 }); }, "Add"), "btn--primary"))),

    ...section("Earn rates", table(["Product", "Category", "Earns", "Cap", ""], rates.map((r) => [r.product, r.category || "everything",
      r.kind === "cash" ? r.rate_bp / 100 + "%" : `${r.points_x100 / 100}x ${r.program}`,
      (r.cap_cents ? `${money(r.cap_cents)} per ${r.cap_period}` : "") + (r.ends ? ` until ${fmtDate(r.ends)}` : "") + (r.needs_activation ? " · activate" : ""),
      del(`/earn-rates/${r.id}`, "this rate")])),
      h("div", { class: "actions" }, button("Add an earn rate", () => formDialog("Add an earn rate", [
        { name: "product", label: "Card product", required: true },
        { name: "category", label: "Category", hint: "Leave empty for everything else" },
        { name: "kind", label: "Earns", type: "select", value: "cash", options: [["cash", "Cash back"], ["points", "Points"]] },
        { name: "rate_bp", label: "Percent back", type: "percent", hint: "For cash back" },
        { name: "points_x100", label: "Points per dollar", type: "x100", hint: "For points" },
        { name: "program", label: "Points program" },
        { name: "cap_cents", label: "Spend cap", type: "money" },
        { name: "cap_period", label: "Cap resets each", type: "select", value: "", options: [["", "No cap"], "month", "quarter", "year"] },
        { name: "starts", label: "Starts", type: "date" },
        { name: "ends", label: "Ends", type: "date" },
        { name: "needs_activation", label: "Must be activated", type: "check" },
      ], (v) => { for (const k of ["starts", "ends"]) if (!v[k]) delete v[k]; return api("POST", "/earn-rates", v); }, "Add"), "btn--primary"))),

    ...section("Point values", table(["Program", "#Cents per point", ""], values.map((p) => [p.program, (p.centicents / 100).toFixed(2),
      del(`/point-values/${encodeURIComponent(p.program)}`, p.program)])),
      h("div", { class: "actions" }, button("Set a point value", () => formDialog("Set a point value", [
        { name: "program", label: "Points program", required: true },
        { name: "centicents", label: "Cents per point", type: "x100", required: true, hint: "Such as 1.5" },
      ], (v) => api("PUT", "/point-values", v)), "btn--primary"))),

    ...section("Deals", table(["Store", "Kind", "Source", "Ends", ""], deals.map((d) => [merchantOf[d.merchant]?.name, layerName[d.kind], d.source, fmtDate(d.ends),
      del(`/deals/${d.id}`, "this deal")])),
      h("div", { class: "actions" }, button("Add a deal", () => formDialog("Add a deal", [
        { name: "merchant_name", label: "Store", required: true, list: "stores" },
        { name: "kind", label: "Kind", type: "select", value: "portal_cash", options: kinds.filter(([k]) => !["earn", "card_offer", "credit"].includes(k)) },
        { name: "source", label: "Source", required: true, hint: "The portal, reseller or where the code came from" },
        { name: "rate_bp", label: "Percent", type: "percent", hint: "Portal rate, or a percent-off code" },
        { name: "amount_cents", label: "Amount off", type: "money", hint: "For a fixed code or coupon" },
        { name: "points_x100", label: "Points per dollar", type: "x100", hint: "For a points portal" },
        { name: "program", label: "Points program" },
        { name: "price_cents", label: "Gift card price", type: "money" },
        { name: "face_cents", label: "Gift card face value", type: "money" },
        { name: "code", label: "Code" },
        { name: "limit", label: "Limits" },
        { name: "ends", label: "Ends", type: "date" },
        { name: "url", label: "Link" },
      ], (v) => { if (!v.ends) delete v.ends; return api("POST", "/deals", v); }, "Add"), "btn--primary")),
      h("datalist", { id: "stores" }, merchants.map((m) => h("option", { value: m.name })))),

    ...section("Stacking rules", h("p", { class: "muted" }, "Whether two layers pay together. Pairs with no rule use cautious defaults and are shown as not confirmed."),
      table(["Layers", "Store", "Answer", "Note", ""], layers.map((r) => [`${layerName[r.kind_a]} + ${layerName[r.kind_b]}`, merchantOf[r.merchant]?.name || "everywhere",
        (r.combines ? "combine" : "do not combine") + (r.confirmed ? "" : " (not confirmed)"), r.note, del(`/layer-rules/${r.id}`, "this rule")])),
      h("div", { class: "actions" }, button("Add a rule", () => formDialog("Add a stacking rule", [
        { name: "kind_a", label: "Layer", type: "select", value: "portal_cash", options: kinds },
        { name: "kind_b", label: "With layer", type: "select", value: "gift_card", options: kinds },
        { name: "merchant", label: "At", type: "select", options: [["", "Every store"], ...merchants.map((m) => [m.id, m.name])] },
        { name: "combines", label: "They pay together", type: "check" },
        { name: "confirmed", label: "I have seen this work (or fail) myself", type: "check" },
        { name: "note", label: "Note" },
      ], (v) => { if (!v.merchant) delete v.merchant; return api("POST", "/layer-rules", v); }, "Add"), "btn--primary")))];
}

async function proofView() {
  const [cards, feed, expectations, txns] = await Promise.all([get("/cards"), get("/feed"), get("/expectations"), get("/transactions?limit=100")]);
  const cardOf = byId(cards);
  const file = h("input", { type: "file", accept: ".csv,text/csv", name: "file", required: true });
  const importForm = h("form", { class: "card", onsubmit: (ev) => {
    ev.preventDefault();
    const f = importForm.elements;
    act(async () => {
      const q = new URLSearchParams({ card: f.card.value });
      if (f.sign.value) q.set("sign", f.sign.value);
      const res = await api("POST", "/transactions/import?" + q, await file.files[0].text(), "text/csv");
      const rec = res.reconciled;
      toast(`${res.imported.inserted} new of ${res.imported.rows} rows; ${rec.matched} credits matched, ${rec.credits_read} credit uses read, ${rec.marked_used} offers marked used` +
        (rec.fees_read ? "; annual fee read" : ""));
    });
  } },
    fieldNode({ name: "card", label: "Card", type: "select", options: cards.map((c) => [c.id, cardName(c)]) }),
    h("label", { class: "field" }, h("span", {}, "The issuer's CSV export"), file, h("small", {}, "Importing the same file twice adds nothing twice. The file is not kept.")),
    fieldNode({ name: "sign", label: "Charges are", type: "select", options: [["", "Work it out"], ["charges_positive", "Positive numbers"], ["charges_negative", "Negative numbers"]] }),
    h("div", { class: "actions" }, h("button", { class: "btn btn--primary", type: "submit", disabled: !cards.length }, "Import")));

  const credits = txns.filter((t) => t.amount_cents < 0 && !t.matched);
  const chip = { open: "chip--warn", flagged: "chip--danger", matched: "chip--good", dismissed: "" };
  const expList = expectations.filter((e) => e.status !== "dismissed").map((e) => h("article", { class: "card stack" },
    h("div", { class: "row" }, h("div", { class: "grow" }, h("div", { class: "title" }, e.title),
      h("div", { class: "muted" }, `${cardName(cardOf[e.card])} · expected since ${fmtDate(e.from)}` + (e.txn ? ` · posted ${fmtDate(e.txn.posted_on)}: ${e.txn.description}` : ""))),
      h("div", { class: "stack" }, h("div", { class: "amount" }, e.txn ? money(-e.txn.amount_cents) : e.amount_cents ? money(e.amount_cents) : ""),
        h("span", { class: "chip " + chip[e.status] }, e.status === "flagged" ? "not posted" : e.status))),
    e.status !== "matched" && h("div", { class: "actions" },
      credits.some((t) => t.card === e.card) && button("Match by hand", () => formDialog("Which credit is it?", [
        { name: "txn", label: "Credit", type: "select", options: credits.filter((t) => t.card === e.card).map((t) => [t.id, `${fmtDate(t.posted_on)} · ${money(-t.amount_cents)} · ${t.description}`]) },
      ], (v) => api("POST", `/expectations/${e.id}/resolve`, { status: "matched", txn: v.txn }), "Match")),
      button("Dismiss", () => act(() => api("POST", `/expectations/${e.id}/resolve`, { status: "dismissed" }), "Dismissed"), "btn--quiet")),
    e.status === "matched" && h("div", { class: "actions" }, button("Unmatch", () => act(() => api("POST", `/expectations/${e.id}/resolve`, { status: "open" })), "btn--quiet"))));

  return [h("h1", {}, "Statements"),
    ...section("Import transactions", importForm),
    ...section("Transaction feed", feed.configured
      ? [feed.accounts.length ? feed.accounts.map((a) => h("div", { class: "card row" },
          h("div", { class: "grow" }, h("div", { class: "title" }, a.name), h("div", { class: "muted" }, [a.org, a.synced_at && `synced ${fmtTime(a.synced_at)}`].filter(Boolean).join(" · "))),
          h("select", { "aria-label": `Card for ${a.name}`, onchange: (e) => act(() => api("PUT", `/feed/accounts/${encodeURIComponent(a.id)}`, { card: e.target.value }), "Saved") },
            h("option", { value: "" }, "Not a card of mine"), cards.map((c) => h("option", { value: c.id, selected: c.id === a.card }, cardName(c)))))) : empty("No accounts seen yet."),
        h("div", { class: "actions" }, button("Sync now", () => act(async () => {
          const r = await api("POST", "/feed/sync");
          toast(`${r.synced.inserted} new transactions; ${r.reconciled.matched} credits matched, ${r.reconciled.credits_read} credit uses read`);
        })))]
      : h("p", { class: "muted" }, "No read-only feed is set up on the server. CSV import works without one.")),
    ...section("Expected credits", expList.length ? expList : empty("Nothing expected. Marking an offer or a credit used starts the wait for it to post.")),
    ...section("Recent transactions", txns.length ? table(["Posted", "Card", "Description", "#Amount"], txns.map((t) => [fmtDate(t.posted_on), cardName(cardOf[t.card]),
      t.description, t.amount_cents < 0 ? h("span", { class: "chip chip--good" }, money(-t.amount_cents) + " credit") : money(t.amount_cents)])) : empty("No transactions imported."))];
}

async function placesView() {
  const [places, merchants] = await Promise.all([get("/places"), get("/merchants")]);
  const merchantOf = byId(merchants);
  return [h("h1", {}, "Places"),
    h("p", { class: "muted" }, "The Android app watches for these places on the phone and, on reaching one, tells you the best card for that store, once a day per place. Switch that on in the app's settings; the phone's position never leaves it. Without the app, a phone automation can post a position to /api/v1/location instead, and the server pushes the same advice. The position is not stored."),
    places.length ? places.map((p) => h("div", { class: "card row" },
      h("div", { class: "grow" }, h("div", { class: "title" }, p.label || merchantOf[p.merchant]?.name),
        h("div", { class: "muted" }, `${merchantOf[p.merchant]?.name} · ${(p.lat_e6 / 1e6).toFixed(5)}, ${(p.lon_e6 / 1e6).toFixed(5)} · within ${p.radius_m} m`)),
      button("Delete", () => confirmThen("Delete this place?", () => api("DELETE", `/places/${p.id}`), "Deleted"), "btn--quiet btn--danger"))) : empty("No places saved."),
    h("div", { class: "actions" }, button("Add a place", () => {
      if (!merchants.length) return toast("There are no stores yet", true);
      formDialog("Add a place", [
        { name: "merchant", label: "Store", type: "select", options: merchants.map((m) => [m.id, m.name]) },
        { name: "label", label: "Label", hint: "Such as the street" },
        { name: "lat", label: "Latitude", required: true, hint: "Degrees, such as 47.6062" },
        { name: "lon", label: "Longitude", required: true },
        { name: "radius_m", label: "Radius in metres", type: "number", value: 150 },
      ], (v) => {
        const lat = parseFloat(v.lat), lon = parseFloat(v.lon);
        if (Number.isNaN(lat) || Number.isNaN(lon)) throw new Error("Latitude and longitude must be numbers");
        return api("POST", "/places", { merchant: v.merchant, label: v.label, radius_m: v.radius_m, lat_e6: Math.round(lat * 1e6), lon_e6: Math.round(lon * 1e6) });
      }, "Add");
    }, "btn--primary"))];
}

async function logView() {
  const [log, cards] = await Promise.all([get("/add-log"), get("/cards")]);
  const cardOf = byId(cards);
  const chip = { added: "chip--good", failed: "chip--danger", skipped: "chip--warn" };
  return [h("h1", {}, "Add log"), h("p", { class: "muted" }, "Adding an offer is the only thing the extension ever does on a card account. Every attempt is here."),
    log.length ? table(["When", "Store", "Card", "By", "Outcome"], log.map((a) => [fmtTime(a.planned_at), `${a.merchant_name}: ${a.title}`, cardName(cardOf[a.card]), words(a.requested_by),
      [h("span", { class: "chip " + (chip[a.outcome] || "") }, a.outcome || "planned"), a.error ? " " + a.error : ""]])) : empty("Nothing has been added automatically.")];
}

async function settingsView() {
  const s = await get("/settings");
  const days = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];
  const fields = [
    { name: "floor_cents", label: "Do not alert for less than", type: "money", value: s.floor_cents },
    { name: "lead_days", label: "Alert this many days ahead", value: s.lead_days.join(", "), hint: "Comma separated, such as 7, 2" },
    { name: "digest_day", label: "Weekly digest day", type: "select", value: String(s.digest_day), options: days.map((d, i) => [String(i), d]) },
    { name: "digest_hour", label: "Digest hour (0 to 23)", type: "number", value: s.digest_hour },
    { name: "offer_margin_days", label: "Days of margin before an offer expires", type: "number", value: s.offer_margin_days },
    { name: "queue_all_added", label: "Queue every added offer, not only starred and watched ones", type: "check", value: s.queue_all_added },
    { name: "sweep_window_hours", label: "Hours a read stays fresh for the one-card rule", type: "number", value: s.sweep_window_hours },
    { name: "unposted_after_days", label: "Flag a credit not posted after (days)", type: "number", value: s.unposted_after_days },
    { name: "fee_notice_days", label: "Review an annual fee this many days ahead", type: "number", value: s.fee_notice_days },
    { name: "fee_texts", label: "How an annual fee reads on a statement", value: (s.fee_texts || []).join(", "),
      hint: "Comma separated. A charge whose description holds one of these is read as the card's annual fee" },
    { name: "owner", label: "Owner name for new cards", value: s.owner },
    { name: "portal_link_template", label: "Portal comparison link", value: s.portal_link_template, hint: "{slug} becomes the store name" },
  ];
  const form = h("form", { class: "card", onsubmit: (ev) => {
    ev.preventDefault();
    act(async () => {
      const v = readFields(form, fields);
      v.lead_days = v.lead_days.split(",").map((x) => parseInt(x, 10)).filter((n) => !Number.isNaN(n));
      v.digest_day = Number(v.digest_day);
      v.fee_texts = v.fee_texts.split(",").map((x) => x.trim()).filter(Boolean);
      await api("PUT", "/settings", v);
    }, "Saved");
  } }, fields.map(fieldNode), h("div", { class: "actions" }, h("button", { class: "btn btn--primary", type: "submit" }, "Save")));
  return [h("h1", {}, "Settings"), form,
    ...(native
      ? section("This phone", h("p", { class: "muted" }, "Where the app keeps its data, the home-screen widget and arrival alerts."),
        h("div", { class: "actions" }, button("App settings", () => native.openSetup())))
      : section("This browser", h("p", { class: "muted" }, "The API token is kept in this browser only."),
        h("div", { class: "actions" }, button("Forget the token", () => { localStorage.removeItem(TOKEN_KEY); render(); }, "btn--danger"))))];
}

// ---------- shell ----------

const routes = [["queue", "Queue", queueView], ["offers", "Offers", offersView], ["credits", "Credits", creditsView],
  ["advise", "Advise", adviseView], ["cards", "Cards", cardsView], ["more", "More", moreView]];

function loginView(message) {
  const form = h("form", { class: "card login", onsubmit: (ev) => {
    ev.preventDefault();
    localStorage.setItem(TOKEN_KEY, form.elements.token.value.trim());
    render();
  } },
    h("h1", {}, "Cashbacks"),
    message && h("p", { class: "banner banner--warn" }, message),
    h("label", { class: "field" }, h("span", {}, "API token"),
      h("input", { name: "token", type: "password", autocomplete: "current-password", required: true }),
      h("small", {}, "The token the server was started with. It stays in this browser.")),
    h("div", { class: "actions" }, h("button", { class: "btn btn--primary", type: "submit" }, "Open")));
  return [form];
}

let drawing = 0;
let refused = false;
async function render() {
  const [name = "queue", sub] = location.hash.replace(/^#\/?/, "").split("/");
  const route = routes.find((r) => r[0] === name) || routes[0];
  const signedIn = !!token();
  const tabs = document.getElementById("tabs");
  tabs.hidden = !signedIn;
  tabs.replaceChildren(...routes.map(([id, label]) => h("a", { href: `#/${id}`, "aria-current": id === route[0] ? "page" : null }, label)));

  const mine = ++drawing;
  const scroll = window.scrollY;
  let nodes;
  if (!signedIn) {
    nodes = loginView(refused && "The server refused that token.");
    refused = false;
  } else {
    try {
      nodes = await route[2](sub);
    } catch (err) {
      if (err.status === 401 && !native) {
        localStorage.removeItem(TOKEN_KEY);
        saved.clear(); // what was kept belongs to the token that read it
        refused = true;
        return render();
      }
      nodes = [h("h1", {}, route[1]), h("p", { class: "banner banner--warn" }, err.message), button("Try again", render)];
    }
  }
  if (mine !== drawing) return; // a newer draw has started
  main.replaceChildren(...[nodes].flat(Infinity).filter((n) => n != null && n !== false));
  window.scrollTo(0, scroll);
}

// The developer badge: full screen until its three-second animation ends,
// or until it is tapped.
const flash = document.getElementById("dev-flash");
document.getElementById("dev").addEventListener("click", () => { flash.hidden = false; });
flash.addEventListener("click", () => { flash.hidden = true; });
flash.addEventListener("animationend", (e) => { if (e.target === flash) flash.hidden = true; });

// The running version, under the name in the header. The server reports it
// without a token.
fetch("/api/v1/health").then((r) => r.json()).then((health) => {
  document.getElementById("version").textContent = health.version || "";
  localStorage.setItem("cashbacks.version", health.version || "");
}).catch(() => {
  document.getElementById("version").textContent = localStorage.getItem("cashbacks.version") || "";
});

// Installable, and the shell opens offline. Browsers offer service workers
// on https and localhost only; the Android app needs none.
if ("serviceWorker" in navigator && !native) navigator.serviceWorker.register("sw.js").catch(() => {});

window.addEventListener("hashchange", () => { window.scrollTo(0, 0); render(); });
render();
