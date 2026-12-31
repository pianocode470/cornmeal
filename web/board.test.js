// Tests for static/board.js: the amount control on Prep Day recipes, and
// when pressing a card picks it up.
// Node built-ins only: node --test web/board.test.js
"use strict";

const test = require("node:test");
const assert = require("node:assert");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const source = fs.readFileSync(path.join(__dirname, "static", "board.js"), "utf8");

function makeNode(text = "") {
  return {
    textContent: text, children: [], listeners: {},
    addEventListener(type, fn) { this.listeners[type] = fn; },
    setAttribute() {},
    append(...nodes) { this.children.push(...nodes); },
  };
}

// start runs board.js on a stand-in page and returns the control for one
// recipe, with every change the server is sent.
function start(scale, api) {
  const nodes = {};
  const sent = [];
  const context = vm.createContext({
    document: { getElementById: (id) => (nodes[id] ||= makeNode()), addEventListener() {} },
    el: (tag, text) => makeNode(text),
    api: (method, url, body) => { sent.push([method, url, body.scale]); return api(body); },
  });
  vm.runInContext(source, context);
  const it = { id: 7, title: "Soup", scale };
  const [less, now, more] = context.amountStepper(it).children;
  const tap = (b) => { if (!b.disabled) b.listeners.click(); };
  return { it, sent, now, less: () => tap(less), more: () => tap(more), saved: () => vm.runInContext("board.saving", context) };
}

test("goes from ½× to 12× and stops at both ends", async () => {
  const s = start(1, async () => {});
  s.less();
  s.less();
  assert.equal(s.now.textContent, "½×");
  const seen = [];
  for (let i = 0; i < 15; i++) { s.more(); seen.push(s.it.scale); }
  assert.deepEqual(seen, [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 12, 12, 12]);
  await s.saved();
});

test("an in-between amount goes to the nearest whole one", async () => {
  const s = start(0.75, async () => {});
  s.more();
  assert.equal(s.now.textContent, "1×");
  await s.saved();
});

test("quick taps are saved one at a time, in order", async () => {
  let busy = 0;
  const s = start(1, async () => {
    assert.equal(busy++, 0, "two saves at once");
    await new Promise((r) => setTimeout(r, 5));
    busy--;
  });
  s.more(); s.more(); s.less();
  await s.saved();
  assert.deepEqual(s.sent, [["PATCH", "/api/plan/7", 2], ["PATCH", "/api/plan/7", 3], ["PATCH", "/api/plan/7", 2]]);
});

// press puts a finger or mouse down on a card and returns what happens to it.
function press(pointerType) {
  const page = {};
  const document = {
    getElementById: () => makeNode(),
    addEventListener(type, fn) { page[type] = fn; },
    removeEventListener(type) { delete page[type]; },
  };
  const context = vm.createContext({ document, setTimeout: (fn) => { card.hold = fn; }, clearTimeout() { card.hold = null; } });
  vm.runInContext(source, context);
  const classes = new Set();
  const card = Object.assign(makeNode(), { hold: null, picked: 0, classes, classList: { add: (c) => classes.add(c), remove: (c) => classes.delete(c) } });
  context.startDrag = () => { card.picked++; };
  context.makeDraggable(card, null, {});
  card.listeners.pointerdown({ button: 0, pointerId: 1, pointerType, clientX: 0, clientY: 0, target: { closest: () => null } });
  card.move = (x, pointerId = 1) => page.pointermove?.({ pointerId, clientX: x, clientY: 0 });
  card.up = () => page.pointerup?.({ pointerId: 1 });
  return card;
}

test("a pressed card shows it, and a click doesn't pick it up", () => {
  const card = press("mouse");
  assert.ok(card.classes.has("pressed"));
  card.up();
  card.move(50);
  assert.equal(card.picked, 0);
  assert.equal(card.classes.size, 0);
});

test("a quick mouse picks the card up even once it is off the card", () => {
  const card = press("mouse");
  card.move(4);
  assert.equal(card.picked, 0);
  card.move(500);
  assert.equal(card.picked, 1);
  assert.equal(card.classes.size, 0);
});

test("a finger has to hold first; a swipe scrolls and another finger changes nothing", () => {
  const held = press("touch");
  held.move(50, 2);
  held.hold();
  assert.equal(held.picked, 1);
  const swiped = press("touch");
  swiped.move(50);
  assert.equal(swiped.hold, null);
  assert.equal(swiped.picked, 0);
  assert.equal(swiped.classes.size, 0);
});
