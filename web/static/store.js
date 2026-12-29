// Store mode: the grocery list, exported onto this device. From then on it
// stands on its own: crossing off, adding and finishing never contact the
// server, so it works at the store with no signal.
// List data is always inserted with textContent, never innerHTML.
"use strict";

// storeList is {title, saved_at, acked, offline, sent_id, reported, items: [{text, need, section, recipes,
// home, got, added}]} or null when nothing was exported. offline says if the
// app itself can reopen with no signal: "saving", "ready", "insecure" (plain
// http) or "failed".
let storeList = readStore();

let askingReplace = false; // asking whether the list on screen may replace it

function readStore() {
  try {
    const s = JSON.parse(localStorage.getItem("storeList") || "null");
    if (s && Array.isArray(s.items)) return s;
  } catch { /* nothing saved, or private mode */ }
  return null;
}

// saveStore reports whether the list really is on this device.
function saveStore() {
  try {
    if (!storeList) {
      localStorage.removeItem("storeList");
      return true;
    }
    const text = JSON.stringify(storeList);
    localStorage.setItem("storeList", text);
    return localStorage.getItem("storeList") === text;
  } catch {
    return false;
  }
}

function storeLeft() {
  return storeList ? storeList.items.filter((it) => !it.home && !it.got) : [];
}

function countText(n) {
  return n === 1 ? "1 item" : `${n} items`;
}

// savedName says which list is saved. The date matters because the same
// title, like "This week's groceries", can belong to an older list.
function savedName() {
  const when = storeList.saved_at;
  if (!when) return `“${storeList.title}”`; // saved before dates were kept
  return `“${storeList.title}”, saved ${when === isoDay(new Date()) ? "today" : dateText(when)}`;
}

// showExport updates the bar under the grocery list and the "you have a
// list" note. With no list loaded, only the note can show. On a computer
// the big button sends the list to a phone, since that's what goes along.
function showExport() {
  const n = shop.data ? shop.data.items.filter((it) => !it.checked).length : 0;
  document.getElementById("export-bar").hidden = !shop.data || shop.data.items.length === 0;
  if (n === 0 || !storeList) askingReplace = false;
  document.getElementById("export-confirm").hidden = !askingReplace;
  document.getElementById("export-start").hidden = askingReplace || Boolean(outgoing);
  drawSent();
  const go = document.getElementById("export-go");
  const other = document.getElementById("export-other");
  go.disabled = n === 0;
  other.hidden = n === 0;
  if (n === 0) go.textContent = "Nothing left to buy";
  else go.textContent = isPhone() ? `Export ${countText(n)} to store mode` : `Send ${countText(n)} to your phone`;
  other.textContent = isPhone() ? "Send to another phone instead" : "Use store mode on this device instead";
  document.getElementById("store-saved").hidden = !storeList;
  document.getElementById("store-replace").hidden = n === 0;
  if (!storeList) return;
  document.getElementById("store-saved-text").textContent =
    `Saved on this device for the store: ${savedName()}. ${storeLeft().length} left to get.`;
  if (askingReplace) {
    document.getElementById("export-confirm-text").textContent =
      `Replace ${savedName()} (${storeLeft().length} left to get) with the list you're looking at, “${groceryTitle()}” (${countText(n)})?`;
  }
}

// putInStore makes items this device's store list and opens store mode.
// sentId is set when another device sent it. It returns false, changing
// nothing, when the browser won't keep it.
function putInStore(title, items, sentId) {
  const before = storeList;
  storeList = {
    title,
    saved_at: isoDay(new Date()),
    acked: false,
    offline: "saving",
    sent_id: sentId || 0,
    // What was ticked at home is already in the kitchen. It goes along,
    // set apart, in case it turns out to be needed after all.
    items: items.map((it) => ({
      text: it.text, need: it.need, section: it.section, recipes: it.recipes, home: it.checked, got: false, added: false,
    })),
  };
  if (!saveStore()) {
    storeList = before;
    return false;
  }
  if (location.hash === "#/store") openStore();
  else location.hash = "#/store"; // opens store mode, which saves the app too
  return true;
}

function exportToStore() {
  askingReplace = false;
  if (putInStore(groceryTitle(), shop.data.items)) return;
  showExport();
  const status = document.getElementById("shop-status");
  status.textContent = "This browser wouldn't save the list. Private browsing or full storage can cause that. Use “Share list” instead.";
  status.hidden = false;
  status.scrollIntoView({ block: "center" });
}

function askToExport() {
  if (storeLeft().length === 0) return exportToStore();
  // Don't throw away a list someone is still using.
  askingReplace = true;
  showExport();
  document.getElementById("export-confirm").scrollIntoView({ block: "nearest" });
}

// saveAppForOffline keeps a copy of the app's own files on this device, so
// it can be opened again with no signal. Browsers only allow that on
// secure pages.
async function saveAppForOffline() {
  if (!window.isSecureContext) return "insecure";
  if (!("serviceWorker" in navigator) || !window.caches) return "failed";
  try {
    await navigator.serviceWorker.register("/sw.js");
    const files = ["/"];
    for (const n of document.querySelectorAll("script[src], link[rel=stylesheet], link[as=font]")) {
      files.push(n.getAttribute("src") || n.getAttribute("href"));
    }
    const cache = await caches.open("foodsday-app");
    await cache.addAll(files.map((f) => new Request(f, { cache: "reload" })));
    // Ready never settles if the worker can't start, so don't wait forever.
    await Promise.race([
      navigator.serviceWorker.ready,
      new Promise((_, no) => setTimeout(() => no(new Error("not ready")), 10000)),
    ]);
    // Ask the browser not to clear this when the phone runs low on space.
    if (navigator.storage && navigator.storage.persist) navigator.storage.persist().catch(() => {});
    return "ready";
  } catch {
    return "failed";
  }
}

function drawStore() {
  const has = Boolean(storeList);
  document.getElementById("store-empty").hidden = has;
  document.getElementById("store-main").hidden = !has;
  document.getElementById("store-reconnect").hidden = reachable;
  document.getElementById("store-to-groceries").hidden = !reachable;
  if (!has) return;

  const left = storeLeft();
  const toBuy = storeList.items.filter((it) => !it.home);
  document.getElementById("store-title").textContent = storeList.title;
  document.getElementById("store-count").textContent = left.length === 0
    ? "Got it all!"
    : `${left.length} to go`;
  setMeter("store-meter", toBuy.length - left.length, toBuy.length);
  drawStoreAck(toBuy.length);

  const box = document.getElementById("store-items");
  box.replaceChildren();
  const sections = [...new Set(left.map((it) => it.section))];
  for (const section of sections) {
    box.append(storeSection(section, left.filter((it) => it.section === section)));
  }
  const got = toBuy.filter((it) => it.got);
  if (got.length) box.append(storeSection(`In your cart (${got.length})`, got));

  const home = storeList.items.filter((it) => it.home);
  const homeBox = document.getElementById("store-home");
  homeBox.hidden = home.length === 0;
  document.getElementById("store-home-title").textContent = `Already at home (${home.length})`;
  document.getElementById("store-home-items").replaceChildren(...home.map((it) => {
    const li = el("li", "", "store-home-item");
    const b = el("button", "Buy it anyway", "button button-quiet button-small");
    b.type = "button";
    b.setAttribute("aria-label", `Buy ${it.text} anyway`);
    b.addEventListener("click", () => changeStore(() => { it.home = false; }));
    li.append(el("span", plainItem(it)), b);
    return li;
  }));
}

function storeSection(title, items) {
  const part = document.createDocumentFragment();
  part.append(sectionHead(title));
  const ul = el("ul", "", "shop-items");
  for (const it of items) {
    const li = el("li", "", "store-row");
    const label = el("label", "", it.got ? "shop-item checked" : "shop-item");
    const tickBox = document.createElement("input");
    tickBox.type = "checkbox";
    tickBox.checked = it.got;
    tickBox.addEventListener("change", () => changeStore(() => { it.got = tickBox.checked; }));
    const text = el("span", "", "shop-text");
    text.append(el("span", it.text));
    const note = itemNote(it, true);
    if (note) text.append(el("span", note, "meta"));
    label.append(tickBox, text);
    li.append(label);
    if (it.added) {
      const x = el("button", "×", "button button-quiet icon-button");
      x.type = "button";
      x.setAttribute("aria-label", `Remove ${it.text}`);
      x.addEventListener("click", () => changeStore(() => {
        storeList.items = storeList.items.filter((other) => other !== it);
      }));
      li.append(x);
    }
    ul.append(li);
  }
  part.append(ul);
  return part;
}

function changeStore(change) {
  change();
  document.getElementById("store-error").hidden = saveStore();
  document.getElementById("store-finish-confirm").hidden = true;
  drawStore();
}

// drawStoreAck confirms the export, and is honest about whether the app
// can be reopened away from home.
function drawStoreAck(n) {
  const box = document.getElementById("store-ack");
  box.hidden = storeList.acked;
  if (storeList.acked) return;
  const title = document.getElementById("store-ack-title");
  const text = document.getElementById("store-ack-text");
  const saving = storeList.offline === "saving";
  const ready = storeList.offline === "ready";
  box.classList.toggle("warn", !saving && !ready);
  document.getElementById("store-ack-ok").disabled = saving;
  document.getElementById("store-copy").hidden = saving || ready;
  if (saving) {
    title.textContent = "Saving to this device…";
    text.textContent = "Stay on your home Wi-Fi for a moment.";
  } else if (ready) {
    title.textContent = `✅ ${countText(n)} saved. You're ready to go.`;
    text.textContent = "This list now lives on this device. You can close the app and open it again at the store, even with no signal.";
  } else {
    title.textContent = `⚠️ ${countText(n)} saved, but keep this page open`;
    text.textContent = (storeList.offline === "insecure"
      ? "You can cross things off with no signal while this page stays open. If your phone closes or reloads it, it can't open again until you're home, because browsers only allow that for https:// addresses. See “Use it over HTTPS” in INSTALL.md."
      : "You can cross things off with no signal while this page stays open. This browser couldn't save the app itself, so if the page is closed or reloaded it can't open again until you're home.")
      + " To be safe, copy the list into your notes too.";
  }
}

// checkOffline saves the app for offline use and notes how that went.
let checking = false;
async function checkOffline() {
  if (checking) return;
  checking = true;
  const result = await saveAppForOffline();
  checking = false;
  if (!storeList) return;
  storeList.offline = result;
  saveStore();
  drawStore();
  reportSaved();
}

function openStore() {
  if (currentView !== "store") window.scrollTo(0, 0); // the confirmation is at the top
  // Also picks up an export that was cut off before the app was saved.
  if (storeList && storeList.offline === "saving") checkOffline();
  document.getElementById("store-finish-confirm").hidden = true;
  document.getElementById("store-reconnect-status").hidden = true;
  drawStore();
}

function finishStore() {
  storeList = null;
  saveStore();
  document.getElementById("store-copy-box").hidden = true;
  drawStore();
  window.scrollTo(0, 0);
}

// storeText is what's left to get as plain text, by section.
function storeText() {
  const left = storeLeft();
  const lines = [storeList.title];
  for (const section of new Set(left.map((it) => it.section))) {
    lines.push("", section);
    for (const it of left) if (it.section === section) lines.push(`- ${plainItem(it)}`);
  }
  return lines.join("\n");
}

document.getElementById("export-go").addEventListener("click", () => {
  if (shop.data) (isPhone() ? askToExport : sendToPhone)();
});
document.getElementById("export-other").addEventListener("click", () => {
  if (shop.data) (isPhone() ? sendToPhone : askToExport)();
});
document.getElementById("export-replace").addEventListener("click", exportToStore);
document.getElementById("export-keep").addEventListener("click", () => {
  askingReplace = false;
  showExport();
});
document.getElementById("store-replace").addEventListener("click", () => {
  if (shop.data) askToExport();
});

document.getElementById("store-ack-ok").addEventListener("click", () => changeStore(() => { storeList.acked = true; }));

document.getElementById("store-copy").addEventListener("click", () => {
  const area = document.getElementById("store-copy-text");
  area.value = storeText();
  document.getElementById("store-copy-box").hidden = false;
  area.focus();
  area.select();
  // The newer clipboard API is HTTPS only, and this button is mostly for
  // plain http. If copying is refused, the text is selected to copy by hand.
  let copied = false;
  try { copied = document.execCommand("copy"); } catch { /* by hand, then */ }
  document.getElementById("store-copy-status").textContent = copied
    ? "Copied. Paste it into your notes app."
    : "Copy this into your notes app:";
});

document.getElementById("store-add").addEventListener("submit", (e) => {
  e.preventDefault();
  const input = document.getElementById("store-add-input");
  const text = input.value.trim();
  if (!text || !storeList) return;
  input.value = "";
  changeStore(() => storeList.items.push({ text, section: "Added by you", recipes: [], home: false, got: false, added: true }));
});

document.getElementById("store-finish").addEventListener("click", () => {
  const left = storeLeft().length;
  if (left === 0) return finishStore();
  document.getElementById("store-finish-text").textContent =
    `${countText(left)} not crossed off yet. Finish anyway? This clears the list from this device.`;
  document.getElementById("store-finish-confirm").hidden = false;
});
document.getElementById("store-finish-yes").addEventListener("click", finishStore);
document.getElementById("store-finish-no").addEventListener("click", () => {
  document.getElementById("store-finish-confirm").hidden = true;
});

document.getElementById("store-reconnect-go").addEventListener("click", async (e) => {
  const button = e.currentTarget;
  const status = document.getElementById("store-reconnect-status");
  button.disabled = true;
  status.hidden = false;
  status.textContent = "Looking for your kitchen…";
  try {
    await connect();
    location.hash = "#/shop";
  } catch {
    status.textContent = "Can't reach your kitchen from here. Try again on your home Wi-Fi.";
  } finally {
    button.disabled = false;
  }
});

// Another tab changed the list: show the same thing here.
window.addEventListener("storage", (e) => {
  if (e.key !== "storeList") return;
  storeList = readStore();
  drawStore();
  showExport();
});
