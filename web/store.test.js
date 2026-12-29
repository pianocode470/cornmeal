// Tests for static/store.js: which list is saved on this device, and that
// it's only replaced when the person says so. Node built-ins only:
// node --test web/store.test.js
"use strict";

const test = require("node:test");
const assert = require("node:assert");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const source = fs.readFileSync(path.join(__dirname, "static", "store.js"), "utf8");
const item = (text) => ({ text, need: "", section: "Produce", recipes: [], checked: false });

// start runs store.js on a stand-in page showing the Prep Day list, with
// the given list already saved.
function start(saved) {
  const nodes = {};
  const node = (id) => (nodes[id] ||= {
    listeners: {},
    addEventListener(type, fn) { this.listeners[type] = fn; },
    scrollIntoView() {},
  });
  const stored = { storeList: JSON.stringify(saved) };
  vm.runInNewContext(source, {
    document: { getElementById: node },
    window: { addEventListener() {} },
    localStorage: { getItem: (k) => stored[k] ?? null, setItem: (k, v) => { stored[k] = v; } },
    location: { hash: "#/shop/anytime" },
    shop: { data: { items: [item("3 bananas"), item("2 onions")] } },
    outgoing: null,
    drawSent() {},
    isPhone: () => true,
    groceryTitle: () => "Groceries for Prep Day",
    isoDay: () => "2026-12-22",
    dateText: (s) => `date ${s}`,
  });
  return { node, click: (id) => node(id).listeners.click(), saved: () => JSON.parse(stored.storeList) };
}

const old = {
  title: "This week's groceries",
  saved_at: "2026-12-15",
  items: [{ text: "1 lemon", got: false, home: false }, { text: "1 lime", got: true, home: false }],
};

test("names the saved list, not the one on screen", () => {
  const s = start(old);
  s.click("export-keep"); // draws the note
  assert.equal(s.node("store-saved").hidden, false);
  assert.equal(s.node("store-saved-text").textContent,
    "Saved on this device for the store: “This week's groceries”, saved date 2026-12-15. 1 left to get.");
});

test("a list saved before dates were kept still shows its name", () => {
  const s = start({ ...old, saved_at: undefined });
  s.click("export-keep");
  assert.match(s.node("store-saved-text").textContent, /“This week's groceries”\. 1 left/);
});

test("replacing asks first, and keeping changes nothing", () => {
  const s = start(old);
  s.click("store-replace");
  assert.equal(s.node("export-confirm").hidden, false);
  assert.match(s.node("export-confirm-text").textContent, /“This week's groceries”.*“Groceries for Prep Day” \(2 items\)/);
  assert.deepEqual(s.saved(), old);
  s.click("export-keep");
  assert.equal(s.node("export-confirm").hidden, true);
  assert.deepEqual(s.saved(), old);
});

test("saying yes saves the list on screen", () => {
  const s = start(old);
  s.click("store-replace");
  s.click("export-replace");
  assert.equal(s.saved().title, "Groceries for Prep Day");
  assert.equal(s.saved().saved_at, "2026-12-22");
  assert.deepEqual(s.saved().items.map((it) => it.text), ["3 bananas", "2 onions"]);
});
