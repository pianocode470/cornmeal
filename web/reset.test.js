// Tests for "Forgot the password?" (static/reset.js). Node built-ins only:
// node --test web/reset.test.js
"use strict";

const test = require("node:test");
const assert = require("node:assert");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const page = vm.createContext({});
vm.runInContext(fs.readFileSync(path.join(__dirname, "static", "reset.js"), "utf8"), page);
const view = (way) => ({ ...page.forgotView({ password_reset: way }) });

test("whoever can get a code gets the form to type it in", () => {
  for (const way of ["here", "container", "terminal"]) assert.deepEqual(view(way), { way, form: true });
});

test("another device is sent to the computer", () => {
  assert.deepEqual(view("computer"), { way: "computer", form: false });
});

test("an answer this page doesn't know still shows a way in", () => {
  assert.deepEqual(view(undefined), { way: "terminal", form: true });
});
