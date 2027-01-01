// Tests for the words around deleting recipes (static/trash.js). Node
// built-ins only: node --test web/trash.test.js
"use strict";

const test = require("node:test");
const assert = require("node:assert");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const page = vm.createContext({});
vm.runInContext(fs.readFileSync(path.join(__dirname, "static", "trash.js"), "utf8"), page);

test("the first warning says it can be put back, and for how long", () => {
  const w = page.trashWarning("Soup");
  assert.match(w.title, /“Soup” to the trash/);
  assert.match(w.text, /put it back for 30 days/);
  assert.match(w.text, /meal plan/);
  assert.ok(!w.forever);
});

test("the second warning says it can't be undone", () => {
  const one = page.foreverWarning(["Soup"]);
  assert.match(one.title, /“Soup” forever/);
  assert.match(one.text, /can't be undone/);
  assert.ok(one.forever);
  assert.match(page.foreverWarning(["Soup", "Stew", "Pie"]).title, /all 3 recipes/);
});

test("both warnings say the PDF stays", () => {
  for (const w of [page.trashWarning("Soup"), page.foreverWarning(["Soup"])]) assert.match(w.text, /PDF in your recipes folder isn't touched/);
});

test("counts down the days", () => {
  const now = new Date("2027-01-01T12:00:00Z");
  assert.match(page.timeLeft("2027-01-31T12:00:00Z", now), /in 30 days$/);
  assert.match(page.timeLeft("2027-01-02T06:00:00Z", now), /in 1 day$/);
  assert.match(page.timeLeft("2027-01-01T11:59:00Z", now), /within the hour$/);
});
