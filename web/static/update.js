// Updates in Settings: says when a new version is out, and installs it with
// one press on computers. Server data is only ever set with textContent.
"use strict";

let updateInfo = null; // the last answer from /api/update
let updateFrom = "";   // the version an update started from in this page
let updateTimer = 0;
let updateSilentSince = 0; // when the server stopped answering, during an update

const UPDATE_GIVE_UP_MS = 5 * 60 * 1000;

// updateView turns the server's answer into what Settings shows.
function updateView(info, now) {
  const v = { text: "", tone: "muted", install: false, check: true, link: "", help: "", progress: null, badge: false };
  if (info.how === "off") {
    v.check = false;
    v.text = "This copy doesn't look for updates.";
    return v;
  }
  if (info.state === "downloading") {
    return { ...v, check: false, text: `Downloading ${info.available}…`, progress: info.percent };
  }
  if (info.state === "installing") {
    return { ...v, check: false, text: "Installing. The app restarts by itself, usually in under a minute.", progress: -1 };
  }
  if (info.available) {
    v.badge = true;
    v.link = info.page;
    v.text = `${info.available} is ready.`;
    if (info.how === "self") {
      v.install = true;
      v.text += " Your recipes, plans and settings stay as they are.";
    } else if (info.how === "container") {
      v.help = "container";
      v.text += " This app runs in a container, so it's updated where you manage your containers:";
    } else {
      v.text += " Download it and start it in place of this one.";
    }
  } else if (info.checked_at) {
    v.text = "You have the newest version.";
  } else {
    v.text = "New versions show up here.";
  }
  const last = info.last;
  const recent = last && now - Date.parse(last.at) < 24 * 60 * 60 * 1000;
  if (last && !last.ok && last.from === info.current) {
    v.tone = "error";
    v.text = `The update to ${last.to} didn't start, so ${last.from} was put back. Nothing was lost.`;
    if (info.available && info.available !== last.to) v.text += ` ${info.available} is ready to try.`;
  } else if (recent && last.ok && last.to === info.current && !info.available) {
    v.text = `Updated from ${last.from}. You have the newest version.`;
  }
  if (info.problem) {
    v.tone = "error";
    v.text = info.problem;
  }
  return v;
}

function drawUpdate() {
  if (!updateInfo) return;
  const v = updateView(updateInfo, Date.now());
  const byId = (id) => document.getElementById(id);
  byId("update-version").textContent = updateInfo.current;
  const status = byId("update-status");
  status.textContent = v.text;
  status.className = v.tone;
  byId("update-install").hidden = !v.install;
  byId("update-install").textContent = v.install ? `Update to ${updateInfo.available}` : "";
  byId("update-check").hidden = !v.check;
  byId("update-check").disabled = updateInfo.state === "checking";
  byId("update-link").hidden = !v.link;
  if (v.link.startsWith("https://")) byId("update-link").href = v.link;
  byId("update-container").hidden = v.help !== "container";
  byId("update-progress").hidden = v.progress === null;
  if (v.progress >= 0 && v.progress !== null) byId("update-bar").value = v.progress;
  else byId("update-bar").removeAttribute("value");
  // The dot leads here, so put a new version where it is seen first.
  if (v.badge) byId("settings").prepend(byId("updates"));
  const link = byId("settings-link");
  link.classList.toggle("has-update", v.badge);
  link.setAttribute("aria-label", v.badge ? "Settings, update ready" : "Settings");
}

// loadUpdate asks the server how things stand and keeps asking while an
// update runs, also through the restart.
async function loadUpdate() {
  clearTimeout(updateTimer);
  try {
    updateInfo = await api("GET", "/api/update");
    updateSilentSince = 0;
  } catch (err) {
    if (!updateFrom) return; // signed out, or no signal
    updateSilentSince ||= Date.now();
    if (Date.now() - updateSilentSince > UPDATE_GIVE_UP_MS) {
      updateFrom = "";
      const status = document.getElementById("update-status");
      status.className = "error";
      status.textContent = "The app hasn't come back yet. On the computer it's installed on, open it again from the Start menu or Applications.";
      document.getElementById("update-progress").hidden = true;
      return;
    }
    updateTimer = setTimeout(loadUpdate, 1500);
    return;
  }
  const busy = updateInfo.state === "downloading" || updateInfo.state === "installing";
  if (busy) updateFrom ||= updateInfo.current;
  if (!busy && updateFrom && updateFrom !== updateInfo.current) {
    location.reload(); // the new version has its own screens
    return;
  }
  if (!busy) updateFrom = "";
  drawUpdate();
  if (busy || updateInfo.state === "checking") updateTimer = setTimeout(loadUpdate, 1000);
}

async function updateAction(path) {
  const buttons = ["update-install", "update-check"].map((id) => document.getElementById(id));
  for (const b of buttons) b.disabled = true;
  const status = document.getElementById("update-status");
  status.className = "muted";
  status.textContent = path.endsWith("check") ? "Checking…" : "Starting…";
  try {
    updateInfo = await api("POST", path);
    for (const b of buttons) b.disabled = false;
    await loadUpdate();
  } catch (err) {
    for (const b of buttons) b.disabled = false;
    status.className = "error";
    status.textContent = err.message;
  }
}

if (typeof document !== "undefined") {
  document.getElementById("update-install").addEventListener("click", () => updateAction("/api/update/install"));
  document.getElementById("update-check").addEventListener("click", () => updateAction("/api/update/check"));
  // An app left open for days still hears about new versions.
  setInterval(() => { if (state.signed_in && !document.hidden && !updateFrom) loadUpdate(); }, 60 * 60 * 1000);
}
