// Sending a grocery list from one device to a phone: plan on the computer,
// shop with the phone. The list waits on the server until a phone, opened
// at home, saves it into its own store mode (see store.js).
// List data is always inserted with textContent, never innerHTML.
"use strict";

let incoming = null; // a list waiting for this phone
let outgoing = null; // the list this device is waiting for a phone to save
let sendTimer = 0;

// isPhone guesses if this device goes to the store. It only picks which
// button is the big one; the other choice is always there too.
function isPhone() {
  return /Android|iPhone|iPad/i.test(navigator.userAgent) || window.matchMedia("(hover: none) and (pointer: coarse)").matches;
}

// The last sent list this device saved, sent or turned down, so it isn't
// offered here again.
function seenList() {
  try { return Number(localStorage.getItem("seenList")); } catch { return 0; }
}

function setSeenList(id) {
  try { localStorage.setItem("seenList", String(id)); } catch { /* private mode: it asks again */ }
}

// ---- The sending side ----

async function sendToPhone() {
  const title = groceryTitle();
  const status = document.getElementById("shop-status");
  const button = document.getElementById("export-go");
  button.disabled = true;
  status.hidden = true;
  try {
    const { id } = await api("POST", shop.path.replace("/api/grocery?", "/api/grocery/sent?"), { title });
    setSeenList(id);
    outgoing = { id, title, saved_on: "" };
  } catch (err) {
    status.textContent = `The list wasn't sent. ${err.message}`;
    status.hidden = false;
    status.scrollIntoView({ block: "center" });
  }
  showExport();
  watchSent();
}

// watchSent keeps the sending screen honest: it says "not on your phone
// yet" until a phone reports that it saved the list.
function watchSent() {
  clearTimeout(sendTimer);
  if (!outgoing || outgoing.saved_on || currentView !== "shop") return;
  sendTimer = setTimeout(async () => {
    if (document.visibilityState === "visible") {
      try {
        const { list } = await api("GET", "/api/grocery/sent");
        outgoing = list;
        showExport();
      } catch { /* try again next time */ }
    }
    watchSent();
  }, 3000);
}

// resumeSent brings the waiting note back when a computer reopens the
// grocery screen before any phone picked the list up.
async function resumeSent() {
  if (!outgoing && !isPhone()) {
    try {
      const { list } = await api("GET", "/api/grocery/sent");
      if (list && !list.saved_on) outgoing = list;
    } catch { /* the note is a reminder, not essential */ }
    showExport();
  }
  watchSent();
}

function drawSent() {
  const box = document.getElementById("sent");
  box.hidden = !outgoing;
  if (!outgoing) return;
  const saved = Boolean(outgoing.saved_on);
  box.classList.toggle("warn", !saved);
  document.getElementById("sent-title").textContent = saved ? `✅ Saved on ${outgoing.saved_on}` : "📱 Not on your phone yet";
  document.getElementById("sent-text").textContent = saved
    ? `“${outgoing.title}” is on it now. Check that phone's screen before you leave: it says if you're ready to go.`
    : `One step left for “${outgoing.title}”: on your home Wi-Fi, open Cornmeal on your phone and tap “Save to this phone”. This page tells you when it's done.`;
  document.getElementById("sent-ok").hidden = !saved;
  document.getElementById("sent-again").hidden = saved;
}

// ---- The phone's side ----

let looking = false;

async function checkIncoming() {
  if (looking || !reachable || !state.signed_in || !isPhone()) return;
  looking = true;
  try {
    await reportSaved();
    const { list } = await api("GET", "/api/grocery/sent");
    incoming = list && !list.saved_on && list.id !== seenList() ? list : null;
  } catch { /* not at home right now */ }
  looking = false;
  drawIncoming();
}

function drawIncoming() {
  const box = document.getElementById("incoming");
  box.hidden = !incoming || !state.signed_in || ["loading", "setup", "signin", "cook"].includes(currentView);
  if (box.hidden) return;
  const n = incoming.items.filter((it) => !it.checked).length;
  let text = `“${incoming.title}”, ${countText(n)} to get, sent from ${incoming.sent_from}. Save it before you leave home.`;
  if (storeLeft().length) {
    text += ` It replaces the list already on this phone, ${savedName()} (${storeLeft().length} left to get).`;
  }
  document.getElementById("incoming-text").textContent = text;
}

// reportSaved tells the server this phone has the list, so the computer
// can say so. If it fails, checkIncoming tries again.
async function reportSaved() {
  const list = storeList;
  if (!list || !list.sent_id || list.reported || list.offline === "saving") return;
  try {
    await api("POST", `/api/grocery/sent/${encodeURIComponent(list.sent_id)}/saved`);
  } catch {
    return;
  }
  list.reported = true;
  if (storeList === list) saveStore();
}

document.getElementById("incoming-save").addEventListener("click", () => {
  const list = incoming;
  if (!list) return;
  const ok = putInStore(list.title, list.items, list.id);
  document.getElementById("incoming-error").hidden = ok;
  if (!ok) return;
  setSeenList(list.id);
  incoming = null;
  drawIncoming();
});
document.getElementById("incoming-no").addEventListener("click", () => {
  if (incoming) setSeenList(incoming.id);
  incoming = null;
  drawIncoming();
});

document.getElementById("sent-again").addEventListener("click", sendToPhone);
document.getElementById("sent-ok").addEventListener("click", () => {
  outgoing = null;
  showExport();
});

document.addEventListener("visibilitychange", () => {
  if (document.visibilityState === "visible") checkIncoming();
});
// For a phone that's already open when the list is sent. Not in store mode:
// at the store there's no server to ask.
setInterval(() => {
  if (document.visibilityState === "visible" && currentView !== "store") checkIncoming();
}, 10000);
