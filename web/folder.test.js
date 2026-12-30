// Tests for the recipes folder in Settings (static/folder.js). Node
// built-ins only: node --test web/folder.test.js
"use strict";

const test = require("node:test");
const assert = require("node:assert");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const page = vm.createContext({});
vm.runInContext(fs.readFileSync(path.join(__dirname, "static", "folder.js"), "utf8"), page);
const view = (session) => ({ ...page.folderView({ signed_in: true, ...session }) });

test("the computer itself can change the folder", () => {
  assert.deepEqual(view({ recipes_dir: "/r", recipes_change: true, recipes_browse: true }),
    { change: true, browse: true, elsewhere: false, fixed: false });
  assert.equal(view({ recipes_dir: "/r", recipes_change: true, recipes_browse: false }).browse, false);
});

test("a phone is told where to change it", () => {
  assert.deepEqual(view({ recipes_dir: "/r", recipes_change: false, recipes_browse: false }),
    { change: false, browse: false, elsewhere: true, fixed: false });
});

test("a container is told its folder is set outside the app", () => {
  assert.deepEqual(view({}), { change: false, browse: false, elsewhere: false, fixed: true });
});
