// Tests for static/sw.js, the part of store mode that opens the app with
// no signal. Node built-ins only: node --test web/sw.test.js
"use strict";

const test = require("node:test");
const assert = require("node:assert");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const source = fs.readFileSync(path.join(__dirname, "static", "sw.js"), "utf8");
const origin = "https://foods.example";

// start runs sw.js with a fake network and the given saved files, and
// returns a function that makes a request through it. A request the worker
// leaves to the browser returns null.
function start(saved, network) {
  const listeners = {};
  const calls = [];
  vm.runInNewContext(source, {
    self: { location: { origin }, addEventListener: (type, fn) => { listeners[type] = fn; } },
    caches: { open: async () => ({ match: async (req) => saved[new URL(req.url).pathname] }) },
    fetch: async (req) => { calls.push(new URL(req.url).pathname); return network(req); },
    setTimeout: (fn) => setTimeout(fn, 20), // don't wait the real 3 seconds
    URL, Date, Promise, Error,
  });
  const get = async (p, init = {}) => {
    let answer = null;
    const request = { url: origin + p, method: "GET", mode: "no-cors", ...init };
    listeners.fetch({ request, respondWith: (r) => { answer = r; } });
    return answer;
  };
  return { get, calls };
}

const files = { "/": "saved page", "/app.js": "saved script" };
const page = { mode: "navigate" };

test("uses the server when it answers", async () => {
  const fresh = { status: 200 };
  const { get } = start(files, async () => fresh);
  assert.strictEqual(await get("/", page), fresh);
  assert.strictEqual(await get("/app.js"), fresh);
});

test("opens the saved app with no signal", async () => {
  const { get, calls } = start(files, async () => { throw new TypeError("offline"); });
  assert.strictEqual(await get("/", page), "saved page");
  assert.strictEqual(await get("/app.js"), "saved script");
  assert.deepStrictEqual(calls, ["/"], "later files must not wait for the network again");
});

test("opens the saved app when the server never answers", async () => {
  const { get } = start(files, () => new Promise(() => {}));
  assert.strictEqual(await get("/", page), "saved page");
});

test("opens the saved app when a proxy says the server is down", async () => {
  const { get } = start(files, async () => ({ status: 502 }));
  assert.strictEqual(await get("/", page), "saved page");
});

test("never touches the API or changes", async () => {
  const { get, calls } = start(files, async () => ({ status: 200 }));
  assert.strictEqual(await get("/api/grocery"), null);
  assert.strictEqual(await get("/healthz"), null);
  assert.strictEqual(await get("/", { method: "POST" }), null);
  assert.deepStrictEqual(calls, []);
});
