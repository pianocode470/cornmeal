// Tests for what static/update.js says in Settings. Node built-ins only:
// node --test web/update.test.js
"use strict";

const test = require("node:test");
const assert = require("node:assert");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const page = vm.createContext({});
vm.runInContext(fs.readFileSync(path.join(__dirname, "static", "update.js"), "utf8"), page);
const now = Date.parse("2026-12-23T12:00:00Z");
const view = (info) => page.updateView({ how: "self", current: "v1.0.0", state: "idle", percent: 0, ...info }, now);

test("a computer install gets one button", () => {
  const v = view({ available: "v1.1.0", page: "https://github.com/x/y" });
  assert.ok(v.install && v.badge);
  assert.match(v.text, /v1\.1\.0 is ready.*stay as they are/);
});

test("a container is told how, without a button that can't work", () => {
  const v = view({ how: "container", available: "v1.1.0", page: "https://github.com/x/y" });
  assert.equal(v.install, false);
  assert.equal(v.help, "container");
  assert.ok(v.badge);
});

test("nothing new, and a copy that can't look", () => {
  assert.equal(view({ checked_at: "2026-12-23T11:00:00Z" }).text, "You have the newest version.");
  const off = view({ how: "off" });
  assert.ok(!off.check && !off.badge && !off.install);
});

test("no buttons while an update runs", () => {
  for (const state of ["downloading", "installing"]) {
    const v = view({ state, available: "v1.1.0", percent: 40 });
    assert.ok(!v.install && !v.check, state);
    assert.notEqual(v.progress, null);
  }
});

test("an update that went back says so, and can be tried again", () => {
  const v = view({ available: "v1.1.0", last: { from: "v1.0.0", to: "v1.1.0", ok: false, at: "2026-12-23T11:59:00Z" } });
  assert.equal(v.tone, "error");
  assert.match(v.text, /put back\. Nothing was lost/);
  assert.ok(v.install);
});

test("the notice shows on the main screens until Later is pressed", () => {
  const info = { available: "v1.1.0", state: "idle" };
  for (const screen of ["home", "plan", "shop", "settings"]) assert.match(page.updateNotice(info, screen, ""), /v1\.1\.0 is ready/);
  for (const screen of ["cook", "store", "recipe", "signin"]) assert.equal(page.updateNotice(info, screen, ""), "");
  assert.equal(page.updateNotice(info, "home", "v1.1.0"), "");
  assert.ok(page.updateNotice(info, "settings", "v1.1.0"), "the red dot leads to Settings");
  assert.ok(page.updateNotice({ ...info, available: "v1.2.0" }, "home", "v1.1.0"), "a newer version shows again");
  assert.equal(page.updateNotice({ ...info, state: "installing" }, "home", ""), "");
  assert.equal(page.updateNotice({ state: "idle" }, "home", ""), "");
  assert.equal(page.updateNotice(null, "home", ""), "");
});

test("Settings says when it last looked, and whether it looks by itself", () => {
  const ago = () => "just now";
  assert.equal(page.updateWhen({ auto: true, checked_at: "x" }, ago), "Last checked just now. Cornmeal looks by itself about once an hour.");
  assert.match(page.updateWhen({ auto: false }, ago), /only looks when you press/);
});

test("Updates stays in its place in Settings", () => {
  assert.doesNotMatch(fs.readFileSync(path.join(__dirname, "static", "update.js"), "utf8"), /prepend\(/);
});

test("a finished update is mentioned for a day", () => {
  const last = { from: "v0.9.0", to: "v1.0.0", ok: true, at: "2026-12-23T11:59:00Z" };
  assert.match(view({ checked_at: "x", last }).text, /^Updated from v0\.9\.0/);
  assert.doesNotMatch(view({ checked_at: "x", last: { ...last, at: "2026-12-20T00:00:00Z" } }).text, /Updated/);
});
