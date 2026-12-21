// omm8's web UI: the M8's screen, the player's buttons, omm8's side.
"use strict";

const BUTTONS = { left: 1 << 7, up: 1 << 6, down: 1 << 5, shift: 1 << 4, play: 1 << 3, right: 1 << 2, option: 1 << 1, edit: 1 << 0 };
const KEYS = { ArrowLeft: "left", ArrowUp: "up", ArrowDown: "down", ArrowRight: "right", ShiftLeft: "shift", ShiftRight: "shift", Space: "play", KeyZ: "option", KeyX: "edit" };
// The standard gamepad mapping: d-pad 12-15, A edit, B option, select shift, start play.
const PAD = { 12: "up", 13: "down", 14: "left", 15: "right", 0: "edit", 1: "option", 8: "shift", 9: "play" };

const $ = (id) => document.getElementById(id);
// HASH is the address's options: #shot, #tool=NAME, or both (#shot&tool=m8_read).
const HASH = new URLSearchParams(location.hash.slice(1));
const canvas = $("screen");
const ctx = canvas.getContext("2d");

// -- the screen --------------------------------------------------------------------

let last = null; // the last frame, redrawn on resize

// MAX_SCALE is the screen's largest scale: a 480x320 screen is at most
// 960x640 CSS pixels.
const MAX_SCALE = 2;

// NARROW is ui.css's breakpoint: below it, the side column goes under the
// screen.
const NARROW = window.matchMedia("(max-width: 899px)");

// fit is the screen's CSS scale: all the room it has, leaving room for the
// side column when the window is wide. 62px are the page's padding (2 x 20)
// and the screen card's padding and border (2 x 11). clientWidth leaves out
// the scrollbar.
function fit(w) {
  const width = document.documentElement.clientWidth;
  const side = NARROW.matches ? 0 : 360;
  const room = (width - 62 - side) / w;
  return Math.max(0.5, Math.min(MAX_SCALE, room));
}

function draw(f) {
  last = f;
  const [w, h] = f.size;
  const css = fit(w);
  const k = css * (window.devicePixelRatio || 1); // canvas pixels per M8 pixel
  if (canvas.width !== Math.round(w * k)) {
    canvas.width = Math.round(w * k);
    canvas.height = Math.round(h * k);
  }
  canvas.style.width = `${w * css}px`;
  canvas.style.height = `${h * css}px`;
  const [cw, ch] = f.cell[0] ? f.cell : [8, 10];
  ctx.setTransform(k, 0, 0, k, 0, 0);
  ctx.fillStyle = f.bg;
  ctx.fillRect(0, 0, w, h);
  for (const [x, y, rw, rh, color] of f.rects) {
    ctx.fillStyle = color;
    ctx.fillRect(x, y, rw, rh);
  }
  if (f.wave) {
    ctx.fillStyle = f.wave.color;
    const x0 = w - f.wave.ys.length;
    f.wave.ys.forEach((y, i) => ctx.fillRect(x0 + i, y, 1, 1));
  }
  // A character's pixels are in its glyph box, which the profile knows (the
  // M8 draws text lower than its position); unknown, a box inside the cell.
  // Its background fills the box, as the M8's does, else the cell.
  const [gx, gy, gw, gh] = f.glyph || [1, 2, cw - 2, ch - 4];
  const back = f.glyph || [0, 0, cw, ch];
  // The M8's font is wide: stretch a monospace font so a capital fills the
  // glyph box, its baseline on the box's bottom.
  ctx.font = `600 100px ${getComputedStyle(document.body).getPropertyValue("--mono")}`;
  ctx.textBaseline = "alphabetic";
  ctx.textAlign = "center";
  const m = ctx.measureText("M");
  const sx = (gw * 0.9) / (m.actualBoundingBoxLeft + m.actualBoundingBoxRight);
  const sy = gh / m.actualBoundingBoxAscent;
  for (const [x, y, c, fg, bg] of f.chars) {
    if (bg) {
      ctx.setTransform(k, 0, 0, k, 0, 0);
      ctx.fillStyle = bg;
      ctx.fillRect(x + back[0], y + back[1], back[2], back[3]);
    }
    ctx.setTransform(k * sx, 0, 0, k * sy, k * (x + gx + gw / 2), k * (y + gy + gh));
    ctx.fillStyle = fg;
    ctx.fillText(c, 0, 0);
  }
  ctx.setTransform(1, 0, 0, 1, 0, 0);
  $("profile").textContent = f.profile;
  $("profile").className = f.notes && f.notes.length ? "chip warn" : "chip pink";
  $("profile").title = (f.notes || []).join("\n");
}

function connect() {
  const es = new EventSource("screen");
  es.addEventListener("frame", (e) => {
    online(true);
    draw(JSON.parse(e.data));
  });
  es.addEventListener("offline", (e) => online(false, JSON.parse(e.data)));
  es.onerror = () => online(false, "no omm8");
}

function online(ok, why) {
  $("dot").className = ok ? "dot ok" : "dot";
  $("conn").textContent = ok ? "connected" : why || "offline";
}

// -- buttons -------------------------------------------------------------------------

const held = new Set(); // the buttons that are down now
let sent = -1; // the last state sent, so a repeat is not sent twice
let sending = Promise.resolve(); // the POSTs, one after the other

// send posts the buttons that are held, as one byte. The posts are chained
// so a release can't overtake the press before it.
function send() {
  let b = 0;
  for (const name of held) b |= BUTTONS[name];
  if (b === sent) return;
  sent = b;
  for (const el of document.querySelectorAll("[data-b]")) el.classList.toggle("down", held.has(el.dataset.b));
  post(b);
}

// post sends a button state. keepalive lets a release leave a closing page.
function post(b) {
  const go = () =>
    fetch("buttons", {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-OMM8": "1" },
      body: JSON.stringify({ b }),
      keepalive: true,
    });
  sending = sending.then(go).catch(() => {
    sent = -1; // not delivered: the next change is sent even if it looks the same
  });
}

// While buttons are held, say so again every second: omm8 lets go of them
// when the page stops saying so (a closed tab, a lost network).
setInterval(() => {
  if (sent > 0) post(sent);
}, 1000);

function press(name, down) {
  if (down) held.add(name);
  else held.delete(name);
  send();
}

// typing is true when a key goes to a form field (the tools card), not to
// the M8.
function typing(e) {
  return e.target instanceof Element && e.target.closest("input, textarea, select") !== null;
}

addEventListener("keydown", (e) => {
  const name = KEYS[e.code];
  if (!name || e.ctrlKey || e.metaKey || e.altKey || typing(e)) return;
  e.preventDefault();
  if (!e.repeat) press(name, true);
});
addEventListener("keyup", (e) => {
  const name = KEYS[e.code];
  if (name) press(name, false);
});
// Let go when the page loses focus, is hidden or closes.
function letGo() {
  held.clear();
  send();
}
addEventListener("blur", letGo);
addEventListener("pagehide", letGo);
document.addEventListener("visibilitychange", () => {
  if (document.hidden) letGo();
});

for (const el of document.querySelectorAll("[data-b]")) {
  el.addEventListener("pointerdown", (e) => {
    el.setPointerCapture(e.pointerId);
    press(el.dataset.b, true);
  });
  for (const ev of ["pointerup", "pointercancel"]) el.addEventListener(ev, () => press(el.dataset.b, false));
}

const padHeld = new Set();

function pollPads() {
  const now = new Set();
  for (const pad of navigator.getGamepads ? navigator.getGamepads() : []) {
    if (!pad) continue;
    for (const [i, name] of Object.entries(PAD)) if (pad.buttons[i] && pad.buttons[i].pressed) now.add(name);
  }
  let changed = false;
  for (const name of now) if (!padHeld.has(name)) { padHeld.add(name); held.add(name); changed = true; }
  for (const name of [...padHeld]) if (!now.has(name)) { padHeld.delete(name); held.delete(name); changed = true; }
  if (changed) send();
  requestAnimationFrame(pollPads);
}

addEventListener("gamepadconnected", (e) => ($("hint").textContent = `gamepad: ${e.gamepad.id}`));

// -- omm8's side ----------------------------------------------------------------------

function item(cell, before, after, right, chipClass) {
  const li = document.createElement("li");
  const c = document.createElement("span");
  c.className = "cell";
  c.textContent = cell;
  const v = document.createElement("span");
  v.className = "vals";
  v.append(before || "--");
  const arrow = document.createElement("span");
  arrow.className = "arrow";
  arrow.textContent = "→";
  v.append(arrow, after || "--");
  li.append(c, v);
  if (right !== undefined) {
    const r = document.createElement("span");
    r.className = chipClass ? `chip ${chipClass}` : "ago";
    r.textContent = right;
    li.append(r);
  }
  return li;
}

function fill(ul, items, empty) {
  ul.replaceChildren(...(items.length ? items : [Object.assign(document.createElement("li"), { className: "empty", textContent: empty })]));
}

const STATUS = { ok: "ok", BUSY: "warn", STOPPED: "warn", FAILED: "bad" };

function show(st) {
  // Whose turn it is: omm8 while it acts, the player until they have left
  // the buttons alone for as long as omm8 waits before a write.
  const playerBusy = st.player_ago !== null && st.player_ago < st.player_idle;
  let turn = "free";
  if (st.acting) {
    turn = "omm8";
  } else if (playerBusy) {
    turn = "player";
  }
  $("turn").textContent = turn;
  $("turn").style.color = st.acting ? "var(--accent)" : "";
  $("player").textContent = st.player_ago === null ? "–" : `${st.player_ago} s ago`;
  $("player").title = st.player_did || "";
  $("view").textContent = st.view || st.error || "–";
  if (st.last) {
    $("last-status").textContent = `${st.last.status} · ${st.last.ago} s ago`;
    $("last-status").className = `chip ${STATUS[st.last.status] || ""}`;
    $("last-reason").textContent = st.last.reason || "";
    fill($("receipts"), st.last.receipts.map((r) => item(r.cell, r.before, r.after)), "nothing written");
  }
  window.lastConductor = st.conductor;
  showConductor(st.conductor);
  fill($("changes"), st.changes.map((c) => item(c.cell, c.before, c.after, c.source, c.source === "user" ? "pink" : "")), "nothing yet");
}

async function refresh() {
  try {
    show(await (await fetch("state")).json());
  } catch {
    // omm8 is gone: the screen's status says so
  }
  setTimeout(refresh, 500);
}

// -- the conductor card: the last timeline m8_conductor wrote ----------------------

// kind is how an effect is drawn: by its command.
function kind(fx) {
  const cmd = fx.slice(0, 3);
  if (cmd === "TBX") return "tbx";
  if (cmd === "VMV") return "vmv";
  if (cmd === "TSP") return "tsp";
  if (cmd === "HOP") return "hop";
  return "other";
}

let shownConductor = "";

function showConductor(c) {
  $("conductor-view").hidden = !c;
  if (!c) {
    shownConductor = "";
    return;
  }
  loadEditor(c);
  $("conductor-status").textContent = c.playing ? "playing" : "not playing";
  $("conductor-status").className = c.playing ? "chip pink" : "chip";
  const key = JSON.stringify([c.track, c.song_row, c.groove, c.bars, c.events]);
  if (key === shownConductor) return;
  shownConductor = key;
  const row = c.song_row.toString(16).toUpperCase().padStart(2, "0");
  $("conductor-where").textContent = `track ${c.track} · song row ${row} · groove ${c.groove} · ${c.bars} bars`;
  // One tick per command, at its bar; a VMV as tall as its volume.
  const ticks = [];
  for (let p = 16; p < c.bars; p += 16) {
    ticks.push(Object.assign(document.createElement("div"), { className: "phrase", style: `left:${(p / c.bars) * 100}%` }));
  }
  for (const e of c.events) {
    e.fx.forEach((fx, i) => {
      if (fx.startsWith("GRV")) return;
      const k = kind(fx);
      const height = k === "vmv" ? Math.max(8, (parseInt(fx.slice(3), 16) / 255) * 100) : 100 - i * 20;
      const t = document.createElement("div");
      t.className = `tick ${k}`;
      t.style.left = `${((e.bar - 0.5) / c.bars) * 100}%`;
      t.style.height = `${height}%`;
      t.title = `bar ${e.bar}${e.time ? ` (${e.time})` : ""}: ${fx}`;
      ticks.push(t);
    });
  }
  $("conductor-strip").replaceChildren(...ticks);
  fill(
    $("conductor-events"),
    c.events.map((e) => {
      const li = document.createElement("li");
      const at = document.createElement("span");
      at.className = "cell";
      at.textContent = `bar ${e.bar}${e.time ? ` · ${e.time}` : ""}`;
      const fx = document.createElement("span");
      fx.className = "fx";
      e.fx.forEach((f, i) => {
        if (i) fx.append(" ");
        fx.append(Object.assign(document.createElement("span"), { className: kind(f), textContent: f }));
      });
      li.append(at, fx);
      return li;
    }),
    "no events",
  );
}

// -- the conductor editor: a timeline written with m8_conductor --------------------

const WHAT = {
  tbx: "start table (00 stops)",
  volume: "volume (VMV)",
  fade: "fade volume",
  transpose: "transpose song",
  fx: "other command",
  stop: "stop the track",
};

let editorTouched = false; // the person changed it: don't load over it
let editorFrom = ""; // the request it was loaded from
let editorBarTicks = 0; // the loaded request's bar_ticks, which the form doesn't show

// input is a field of the editor, wide enough for its placeholder, which is
// also its tooltip.
function input(cls, value, placeholder, size) {
  return Object.assign(document.createElement("input"), {
    className: cls,
    value: value ?? "",
    placeholder,
    title: placeholder,
    size: Math.max(size, placeholder.length),
  });
}

// eventRow is one event of the editor: when, what, and its values.
function eventRow(ev = {}) {
  const row = document.createElement("div");
  row.className = "cd-event";
  const when = input("when", ev.time || (ev.bar ? String(ev.bar) : ""), "bar or m:ss", 6);
  const what = document.createElement("select");
  for (const [k, label] of Object.entries(WHAT)) what.append(new Option(label, k));
  what.value = Object.keys(WHAT).find((k) => k in ev) || "tbx";
  const values = document.createElement("span");
  values.className = "values";
  const fill = () => {
    const v = ev[what.value];
    const fields = {
      tbx: [input("v", v, "81", 3)],
      volume: [input("v", v, "E0", 3)],
      transpose: [input("v", v, "-12", 4)],
      fx: [input("v", v, "SNG04", 6)],
      stop: [],
      fade: [
        input("from", v?.from, "from E0", 6),
        input("to", v?.to, "to 00", 6),
        input("over", v?.over || (v?.bars ? String(v.bars) : ""), "bars or m:ss", 8),
      ],
    }[what.value];
    values.replaceChildren(...fields);
  };
  what.addEventListener("change", () => {
    ev = {};
    fill();
  });
  fill();
  const remove = Object.assign(document.createElement("button"), { type: "button", textContent: "✕", title: "Remove" });
  remove.addEventListener("click", () => {
    row.remove();
    editorTouched = true;
  });
  row.append(when, what, values, remove);
  return row;
}

// eventArgs is a row as an m8_conductor event.
function eventArgs(row) {
  const when = row.querySelector(".when").value.trim();
  const ev = when.includes(":") ? { time: when } : { bar: Number(when) };
  const what = row.querySelector("select").value;
  const v = (cls) => row.querySelector(`.${cls}`)?.value.trim() || "";
  switch (what) {
    case "stop":
      ev.stop = true;
      break;
    case "transpose":
      ev.transpose = Number(v("v"));
      break;
    case "fade": {
      const over = v("over");
      ev.fade = { from: v("from"), to: v("to") };
      if (over.includes(":")) ev.fade.over = over;
      else ev.fade.bars = Number(over);
      break;
    }
    default:
      ev[what] = v("v");
  }
  return ev;
}

// loadEditor fills the editor with the conductor last written, unless the
// person is changing it.
function loadEditor(c) {
  const from = JSON.stringify(c.request || null);
  if (editorTouched || from === editorFrom || !c.request) return;
  editorFrom = from;
  const r = c.request;
  $("cd-track").value = r.track;
  $("cd-row").value = r.song_row;
  $("cd-groove").value = r.groove;
  $("cd-bars").value = r.bars || "";
  editorBarTicks = r.bar_ticks || 0;
  const rows = [];
  for (const e of r.events || []) {
    const when = e.time ? { time: e.time } : { bar: e.bar };
    for (const k of Object.keys(WHAT)) {
      if (k in e && e[k] !== false) rows.push(eventRow({ ...when, [k]: e[k] }));
    }
  }
  $("cd-events").replaceChildren(...rows);
}

async function writeConductor() {
  const track = Number($("cd-track").value);
  const row = $("cd-row").value.trim().toUpperCase();
  const args = {
    track,
    song_row: row,
    groove: $("cd-groove").value.trim().toUpperCase(),
    events: [...$("cd-events").children].map(eventArgs),
  };
  if ($("cd-bars").value) args.bars = Number($("cd-bars").value);
  // Keep the bar length the conductor was written with: 96 is only the default.
  if (editorBarTicks) args.bar_ticks = editorBarTicks;
  // Rewrite the conductor omm8 wrote here; anywhere else, write a new one.
  const last = window.lastConductor;
  if (last && last.track === track && last.song_row === parseInt(row, 16)) args.replace = true;
  $("cd-status").textContent = "writing…";
  $("cd-status").className = "chip pink";
  $("cd-write").disabled = true;
  try {
    const res = await fetch("call", {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-OMM8": "1" },
      body: JSON.stringify({ tool: "m8_conductor", arguments: args }),
    });
    if (!res.ok) throw new Error(await res.text());
    const out = await res.json();
    const status = out.error ? "error" : answerStatus(out.text);
    $("cd-status").textContent = `${status} · ${out.seconds} s`;
    $("cd-status").className = `chip ${out.error ? "bad" : STATUS[status] || "ok"}`;
    $("cd-answer").textContent = out.text;
    if (status === "ok") editorTouched = false;
  } catch (err) {
    $("cd-status").textContent = "error";
    $("cd-status").className = "chip bad";
    $("cd-answer").textContent = err.message;
  } finally {
    $("cd-write").disabled = false;
  }
}

$("cd-add").addEventListener("click", () => {
  $("cd-events").append(eventRow());
  editorTouched = true;
});
$("cd-edit").addEventListener("input", () => {
  editorTouched = true;
});
$("cd-write").addEventListener("click", writeConductor);

// -- the tools card: omm8's MCP tools, run as an agent calls them -------------------
//
// The server runs them through an MCP client of its own, so a call here takes
// turns with the player, returns receipts and meets the safety guard, exactly
// like an agent's. The form is built from each tool's input schema; the last
// arguments of each tool are kept in localStorage.

const tools = {}; // name -> {name, description, input_schema}

// setTools fills the tool picker, and opens the last tool used.
function setTools(list) {
  const select = $("tool");
  for (const tool of list.sort((a, b) => a.name.localeCompare(b.name))) {
    tools[tool.name] = tool;
    select.append(new Option(tool.name, tool.name));
  }
  // The tool named in the address (#tool=m8_read), else the last one used.
  const wanted = HASH.get("tool") || localStorage.getItem("omm8.tool");
  select.value = tools[wanted] ? wanted : "m8_state";
  setStatus("", "ready");
  pickTool();
}

async function loadTools() {
  try {
    const res = await fetch("tools");
    if (!res.ok) throw new Error(await res.text());
    setTools(await res.json());
  } catch {
    setStatus("bad", "no tools");
  }
}

function setStatus(chipClass, text) {
  $("call-status").className = chipClass ? `chip ${chipClass}` : "chip";
  $("call-status").textContent = text;
}

// typeOf is a schema property's type. An optional argument's type can be a
// list such as ["null", "string"]: the type is the one that isn't null.
function typeOf(prop) {
  if (Array.isArray(prop.type)) return prop.type.find((t) => t !== "null") || "string";
  return prop.type || "string";
}

// example is a placeholder for a JSON argument: an array of objects shows
// the keys of one item.
function example(prop) {
  const item = prop.items || {};
  if (typeOf(prop) === "array" && item.properties) {
    const keys = Object.keys(item.properties).map((k) => `"${k}": …`);
    return `[{${keys.join(", ")}}]`;
  }
  return typeOf(prop) === "array" ? "[…]" : "{…}";
}

// field is the form field of one argument.
function field(name, prop, required) {
  const type = typeOf(prop);
  const label = document.createElement("label");
  label.className = "field";
  label.title = prop.description || "";
  const caption = document.createElement("span");
  caption.textContent = required ? `${name} *` : name;

  let input;
  if (prop.enum) {
    input = document.createElement("select");
    input.append(new Option("", ""), ...prop.enum.map((v) => new Option(v, v)));
  } else if (type === "boolean") {
    input = document.createElement("input");
    input.type = "checkbox";
    label.classList.add("check");
  } else if (type === "array" || type === "object") {
    input = document.createElement("textarea");
    input.spellcheck = false;
    input.placeholder = example(prop);
    label.classList.add("wide");
  } else {
    input = document.createElement("input");
    input.type = type === "integer" || type === "number" ? "number" : "text";
    // The description's first clause, short enough to fit; the whole of it
    // is the field's tooltip.
    input.placeholder = prop.description ? prop.description.split(/[.(;]/)[0] : "";
  }
  input.name = name;
  input.dataset.type = type;
  input.addEventListener("input", formChanged);

  if (type === "boolean") label.append(input, caption);
  else label.append(caption, input);
  return label;
}

// pickTool shows the chosen tool: its description and its form.
function pickTool() {
  const tool = tools[$("tool").value];
  localStorage.setItem("omm8.tool", tool.name);

  const [first, ...rest] = (tool.description || "").split("\n\n");
  $("tool-desc-head").textContent = first.replace(/\n/g, " ");
  $("tool-desc-more").textContent = rest.join("\n\n");
  $("tool-desc").classList.toggle("short", rest.length === 0);
  $("tool-desc").open = false;

  const schema = tool.input_schema || {};
  const required = new Set(schema.required || []);
  const form = $("tool-form");
  form.replaceChildren();
  // Required arguments first, then the optional ones, then the flags
  // (force, exact...); each group in the schema's order.
  const rank = ([name, prop]) => {
    if (required.has(name)) return 0;
    return typeOf(prop) === "boolean" ? 2 : 1;
  };
  const props = Object.entries(schema.properties || {});
  props.sort((a, b) => rank(a) - rank(b));
  for (const [name, prop] of props) {
    form.append(field(name, prop, required.has(name)));
  }
  setForm(savedArgs(tool.name));
  formChanged();
}

// readField is a field's argument, or undefined when it is left empty.
// JSON that doesn't parse is sent as text: the tool says what is wrong.
function readField(input) {
  const type = input.dataset.type;
  if (type === "boolean") return input.checked ? true : undefined;
  const text = input.value.trim();
  if (text === "") return undefined;
  if (type === "integer" || type === "number") return Number(text);
  if (type === "array" || type === "object") {
    try {
      input.classList.remove("bad-json");
      return JSON.parse(text);
    } catch {
      input.classList.add("bad-json");
      return text;
    }
  }
  return text;
}

function formArgs() {
  const args = {};
  for (const input of $("tool-form").elements) {
    const value = readField(input);
    if (value !== undefined) args[input.name] = value;
  }
  return args;
}

// setForm puts arguments into the form.
function setForm(args) {
  for (const input of $("tool-form").elements) {
    const value = args[input.name];
    if (input.dataset.type === "boolean") {
      input.checked = value === true;
    } else if (value === undefined) {
      input.value = "";
    } else if (typeof value === "object") {
      input.value = JSON.stringify(value);
    } else {
      input.value = String(value);
    }
  }
}

// formChanged keeps the JSON view in step with the form.
function formChanged() {
  $("tool-json").value = JSON.stringify(formArgs(), null, 1);
}

// Closing the JSON view puts what was typed there back into the form.
$("raw").addEventListener("toggle", () => {
  if ($("raw").open) return;
  try {
    setForm(JSON.parse($("tool-json").value || "{}"));
    $("tool-json").classList.remove("bad-json");
  } catch {
    $("tool-json").classList.add("bad-json");
  }
});

// savedArgs are the arguments of the tool's last run, as keptArgs left them.
function savedArgs(name) {
  try {
    return keptArgs(JSON.parse(localStorage.getItem(`omm8.args.${name}`)) || {});
  } catch {
    return {};
  }
}

// keptArgs is what is saved of a run's arguments: all but those that lift
// the safety guard or the player's turn, which hold for one action only, so
// a later run never starts with them ticked.
function keptArgs(args) {
  const kept = { ...args };
  delete kept.allow_dangerous;
  delete kept.force;
  return kept;
}

// answerStatus is the status an answer starts with, for its chip. Reads
// (m8_state, m8_docs...) have none.
function answerStatus(text) {
  const m = /^(ok|BUSY|STOPPED|FAILED)\b/.exec(text);
  return m ? m[1] : "done";
}

// run calls the tool with the form's arguments, or the JSON view's when it
// is open, and shows the answer as an agent would read it.
async function run() {
  const name = $("tool").value;
  let args;
  if ($("raw").open) {
    try {
      args = JSON.parse($("tool-json").value || "{}");
    } catch (err) {
      setStatus("bad", "bad JSON");
      $("answer").textContent = err.message;
      return;
    }
  } else {
    args = formArgs();
  }
  localStorage.setItem(`omm8.args.${name}`, JSON.stringify(keptArgs(args)));

  setStatus("pink", "running…");
  $("run").disabled = true;
  try {
    const res = await fetch("call", {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-OMM8": "1" },
      body: JSON.stringify({ tool: name, arguments: args }),
    });
    if (!res.ok) throw new Error(await res.text());
    const out = await res.json();
    const status = out.error ? "error" : answerStatus(out.text);
    const chipClass = out.error ? "bad" : STATUS[status] || "ok";
    setStatus(chipClass, `${status} · ${out.seconds} s`);
    $("answer").textContent = out.text;
  } catch (err) {
    setStatus("bad", "error");
    $("answer").textContent = String(err.message || err);
  } finally {
    $("run").disabled = false;
  }
}

$("tool").addEventListener("change", pickTool);
$("run").addEventListener("click", run);
$("tool-form").addEventListener("submit", (e) => {
  e.preventDefault(); // Enter in a field runs the tool, rather than reloading
  run();
});
// Ctrl+Enter runs the tool from anywhere in the card, the JSON view included.
document.querySelector(".tools").addEventListener("keydown", (e) => {
  if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
    e.preventDefault();
    run();
  }
});

// -- the live strip: tempo and position from the M8's MIDI clock, levels ----------------

// METER_FLOOR is the meters' bottom, in dBFS; HOLD_FALL how fast a peak
// hold falls, in dB a second.
const METER_FLOOR = -60;
const HOLD_FALL = 20;

const holds = [METER_FLOOR, METER_FLOOR]; // the peak holds, left and right
let holdAt = 0; // when the holds were last moved, in ms

// meterPct is a level as a share of a meter's width.
function meterPct(db) {
  return Math.max(0, Math.min(100, ((db - METER_FLOOR) / -METER_FLOOR) * 100));
}

// showLive shows the live strip; the card hides when neither part is on.
function showLive(l) {
  const clockOn = l.clock || l.clock_status;
  const levelsOn = l.levels || l.levels_status;
  $("live").hidden = !clockOn && !levelsOn;
  const c = l.clock;
  $("live-clock").hidden = !c;
  $("live-clock-why").textContent = l.clock_status || "";
  const chip = $("live-transport");
  if (c) {
    chip.textContent = c.running ? "▶ playing" : c.ticking ? "■ stopped" : "no clock";
    chip.className = c.running ? "chip ok" : "chip";
    $("live-bpm").textContent = c.bpm ? c.bpm.toFixed(1) : "–";
    $("live-pos").textContent = c.running ? `${c.bar}.${c.beat}.${c.step}` : "–";
    $("live-beats").querySelectorAll("i").forEach((el, i) => el.classList.toggle("on", c.running && i === c.beat - 1));
  } else {
    chip.textContent = clockOn ? "no clock" : "levels";
    chip.className = "chip";
  }
  const v = l.levels;
  $("live-meters").hidden = !v;
  $("live-levels-why").textContent = l.levels_status || "";
  const now = performance.now();
  const fall = holdAt ? ((now - holdAt) / 1000) * HOLD_FALL : 0;
  holdAt = now;
  document.querySelectorAll("#live-meters .meter").forEach((m, i) => {
    const peak = v ? v.peak[i] : METER_FLOOR;
    holds[i] = Math.max(peak, holds[i] - fall);
    m.querySelector(".rms").style.width = `${meterPct(v ? v.rms[i] : METER_FLOOR)}%`;
    m.querySelector(".hold").style.left = `${meterPct(holds[i])}%`;
    m.classList.toggle("clip", !!(v && v.clip) || holds[i] >= -0.1);
    m.querySelector(".db").textContent = v ? peak.toFixed(1) : "–";
  });
}

// connectLive follows the live strip; without the clock and the audio, the
// server answers 204, which ends the EventSource for good.
function connectLive() {
  const es = new EventSource("live");
  es.addEventListener("live", (e) => showLive(JSON.parse(e.data)));
}

// #shot: load the screen and state before the page's load event, for
// headless screenshots (firefox --screenshot), which don't wait.
function shot() {
  for (const [url, use] of [["frame", draw], ["state", show], ["tools", setTools]]) {
    const req = new XMLHttpRequest();
    req.open("GET", url, false);
    req.send();
    if (req.status === 200) use(JSON.parse(req.responseText));
  }
  online(true);
}

addEventListener("resize", () => last && draw(last));
if (HASH.has("shot")) {
  shot();
} else {
  loadTools();
}
connect();
connectLive();
refresh();
requestAnimationFrame(pollPads);
