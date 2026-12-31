// Tests for Technical support and Tip the cook in Settings (static/index.html).
// Node built-ins only: node --test web/support.test.js
"use strict";

const test = require("node:test");
const assert = require("node:assert");
const fs = require("node:fs");
const path = require("node:path");

const html = fs.readFileSync(path.join(__dirname, "static", "index.html"), "utf8");
const settings = html.match(/<main id="settings"[\s\S]*?<\/main>/)[0];

// link finds the one link in a section of Settings.
function link(id) {
  const section = settings.match(new RegExp(`<section id="${id}">[\\s\\S]*?</section>`));
  assert.ok(section, `Settings has no ${id} section`);
  const links = section[0].match(/<a [^>]*>/g);
  assert.strictEqual(links.length, 1);
  return links[0];
}

test("Technical support opens the public project's issues", () => {
  assert.match(link("support"), /href="https:\/\/github\.com\/pianocode470\/cornmeal\/issues"/);
});

test("Tip the cook opens the Buy Me a Coffee page", () => {
  assert.match(link("support-me"), /href="https:\/\/buymeacoffee\.com\/pianocode"/);
});

test("both keep Cornmeal open and don't tell the other site its address", () => {
  for (const id of ["support", "support-me"]) {
    assert.match(link(id), /target="_blank" rel="noopener noreferrer"/);
  }
});

test("nothing loads from the other sites until a link is pressed", () => {
  assert.doesNotMatch(html, /<(script|img|iframe|link)[^>]*(buymeacoffee|github\.com)/);
});
