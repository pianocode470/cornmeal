// Tests for signing out (static/signout.js). Node built-ins only:
// node --test web/signout.test.js
"use strict";

const test = require("node:test");
const assert = require("node:assert");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const page = vm.createContext({});
vm.runInContext(fs.readFileSync(path.join(__dirname, "static", "signout.js"), "utf8"), page);

// server answers the sign-out, then says whether the device is signed in.
const server = (signout, session) => async (method) => {
  const answer = method === "POST" ? signout : session;
  if (answer instanceof Error) throw answer;
  return answer;
};
const down = new Error("no answer");

test("signs out when the server says so", () => page.signOut(server({}, down)));

test("a session that had already ended counts as signed out", () => page.signOut(server(down, { signed_in: false })));

test("still signed in is never shown as signed out", async () => {
  await assert.rejects(page.signOut(server(down, { signed_in: true })), /still signed in/);
  await assert.rejects(page.signOut(server(down, down)), /still signed in/);
});

test("says when a store list on this device goes too", () => {
  assert.match(page.signOutText(true), /store list/);
  assert.doesNotMatch(page.signOutText(false), /store list/);
});
