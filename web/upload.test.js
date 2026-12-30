// Tests for importing picked PDFs (static/upload.js). Node built-ins only:
// node --test web/upload.test.js
"use strict";

const test = require("node:test");
const assert = require("node:assert");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

// load runs upload.js on a stand-in page; answers maps a file name to what
// the server says about it, and a missing name means it can't be reached.
function load(answers = {}) {
  const elements = {};
  const page = {
    sent: [], loads: 0, uploading: false,
    location: { hash: "" },
    document: { getElementById: (id) => (elements[id] ??= { scrollIntoView() {} }) },
    FormData: class { append(_, file) { this.file = file; } },
    fetch: async (_, { body }) => {
      page.sent.push(body.file.name);
      const a = answers[body.file.name];
      if (!a) throw new TypeError("Failed to fetch");
      return { ok: a.status === 201, status: a.status, json: async () => a.body };
    },
    showProgress() {}, onHome: () => true, loadFiles: () => { page.loads++; },
  };
  vm.createContext(page);
  vm.runInContext(fs.readFileSync(path.join(__dirname, "static", "upload.js"), "utf8"), page);
  return { page, status: page.document.getElementById("upload-status"), input: page.document.getElementById("browse-input") };
}
const added = (id) => ({ status: 201, body: { recipe_id: id } });

test("one PDF opens its recipe", async () => {
  const { page } = load({ "a.pdf": added(7) });
  await page.uploadPDFs([{ name: "a.pdf", size: 10 }]);
  assert.equal(page.location.hash, "#/recipe/7");
});

test("several PDFs stay on the list and say how each went", async () => {
  const { page, status, input } = load({
    "a.pdf": added(1),
    "b.pdf": added(2),
    "c.pdf": { status: 409, body: { error: "known" } },
    "d.pdf": { status: 422, body: { error: "This isn't a PDF file." } },
  });
  await page.uploadPDFs(["a.pdf", "b.pdf", "c.pdf", "d.pdf"].map((name) => ({ name, size: 10 })));
  assert.equal(page.location.hash, "");
  assert.equal(page.loads, 1);
  assert.equal(status.textContent, "2 recipes added.\n1 PDF was already imported.\nd.pdf: This isn't a PDF file.");
  assert.equal(status.className, "error");
  assert.equal(input.disabled, false);
});

test("a PDF that is too large isn't sent", async () => {
  const { page, status } = load();
  await page.uploadPDFs([{ name: "big.pdf", size: 51 * 1024 * 1024 }]);
  assert.equal(page.sent.length, 0);
  assert.match(status.textContent, /larger than 50 MB/);
});

test("it stops when the server can't be reached", async () => {
  const { page, status, input } = load({ "a.pdf": added(1) });
  await page.uploadPDFs(["a.pdf", "b.pdf", "c.pdf"].map((name) => ({ name, size: 10 })));
  assert.deepEqual([...page.sent], ["a.pdf", "b.pdf"]);
  assert.match(status.textContent, /1 recipe added\.\nCornmeal can't be reached, so 2 PDFs weren't imported/);
  assert.equal(input.disabled, false);
});
