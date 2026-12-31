// Run with: node --test web/*.test.js
"use strict";
const assert = require("node:assert");
const fs = require("node:fs");
const path = require("node:path");
const test = require("node:test");

const root = path.join(__dirname, "static");
const html = fs.readFileSync(path.join(root, "index.html"), "utf8");

test("every empty screen has its own picture, and it exists", () => {
  const used = [...html.matchAll(/src="(\/art\/[^"]+)"/g)].map((m) => m[1]);
  assert.strictEqual(used.length, 4); // setup, sign in, Recipes with nothing planned, Cook
  assert.strictEqual(new Set(used).size, used.length, "a picture is used twice");
  for (const src of used) assert.ok(fs.statSync(path.join(root, src)).size > 0, src);
  assert.deepStrictEqual(fs.readdirSync(path.join(root, "art")).map((f) => `/art/${f}`).sort(), used.sort());
});
