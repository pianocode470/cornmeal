// Tests for static/look.js: how big a recipe's name is set, its color,
// and which part of an ingredient is its amount. Node built-ins only: node --test web/look.test.js
"use strict";

const test = require("node:test");
const assert = require("node:assert");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const dir = path.join(__dirname, "static");
const look = vm.createContext({});
vm.runInContext(fs.readFileSync(path.join(dir, "look.js"), "utf8"), look);

test("a name is set as big as its longest line allows", () => {
  assert.equal(look.lineLength("Chicken Curry", 3), 7);
  assert.equal(look.lineLength("Sheet-Pan Salmon with Lemon and Asparagus", 3), 16);
  assert.equal(look.lineLength("Pie", 3), 3);
  assert.equal(look.lineLength("Snickerdoodles", 3), 14);
  assert.equal(look.lineLength("", 3), 1);
});

test("a recipe keeps its color on every screen", () => {
  assert.equal(look.fieldOf(8), "2");
  assert.equal(look.fieldOf("8"), "2");
});

test("every picture and font the app asks for is there", () => {
  const text = ["index.html", "app.css"].map((f) => fs.readFileSync(path.join(dir, f), "utf8")).join("\n");
  const files = [...text.matchAll(/["(](\/(?:art|fonts)\/[^")]+)/g)].map((m) => m[1]);
  assert.ok(files.length >= 3);
  for (const f of files) assert.ok(fs.existsSync(path.join(dir, f)), f);
});

test("finds the amount at the start of an ingredient", () => {
  for (const [line, amount] of [
    ["1 1/2 lbs chicken breasts", "1 1/2 lbs"],
    ["1½ tsp salt", "1½ tsp"],
    ["2 grapes", "2"],
    ["4 garlic cloves", "4"],
    ["Salt", ""],
  ]) assert.equal(line.slice(0, look.amountEnd(line)), amount, line);
});
