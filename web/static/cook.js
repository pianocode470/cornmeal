// Cooking mode: one big step at a time, through a queue of recipes. When
// a recipe is done it moves on to the next one. Progress is kept on this
// device, so a reload or a locked phone picks up where you were.
// Server data is always inserted with textContent, never innerHTML.
"use strict";

// cooking is {items: [{recipe_id, scale, title}], index, step, ticked: {}}
// or null when nothing is being cooked.
let cooking = loadCooking();
let cookRecipe = null; // the current recipe, fetched at its scale

function loadCooking() {
  try {
    const c = JSON.parse(localStorage.getItem("cooking") || "null");
    if (c && Array.isArray(c.items) && c.items.length) return c;
  } catch { /* nothing saved, or private mode */ }
  return null;
}

function saveCooking() {
  try {
    if (cooking) localStorage.setItem("cooking", JSON.stringify(cooking));
    else localStorage.removeItem("cooking");
  } catch { /* private mode: progress lasts until the page closes */ }
}

// startCooking begins a new queue and opens cooking mode.
function startCooking(items) {
  cooking = { items, index: 0, step: 0, ticked: {} };
  saveCooking();
  if (location.hash === "#/cook") loadCook();
  else location.hash = "#/cook";
}

async function loadCook() {
  const start = document.getElementById("cook-start");
  const run = document.getElementById("cook-run");
  if (!cooking) {
    setField("plain");
    run.hidden = true;
    start.hidden = false;
    return showCookStart();
  }
  start.hidden = true;
  run.hidden = false;
  drawQueue();
  const finished = cooking.index >= cooking.items.length;
  const it = cooking.items[finished ? cooking.items.length - 1 : cooking.index];
  if (!cookRecipe || cookRecipe.id !== it.recipe_id || cookRecipe.scale !== it.scale) {
    document.getElementById("cook-title").textContent = it.title;
    document.getElementById("cook-step-text").textContent = "Loading…";
    try {
      const params = it.scale === 1 ? "" : `?scale=${it.scale}`;
      cookRecipe = await api("GET", `/api/recipes/${encodeURIComponent(it.recipe_id)}${params}`);
    } catch (err) {
      if (finished) return drawFinished();
      cookRecipe = null; // it may be in the trash; Next then moves on to the next recipe
      document.getElementById("cook-step-text").textContent = err.message;
      return;
    }
  }
  if (finished) drawFinished(); else drawStep();
}

// showCookStart offers today's planned meals when nothing is cooking.
async function showCookStart() {
  const text = document.getElementById("cook-start-text");
  const list = document.getElementById("cook-today");
  const go = document.getElementById("cook-today-go");
  list.replaceChildren();
  go.hidden = true;
  document.getElementById("cook-empty-art").hidden = true;
  text.textContent = "Loading today's meals…";
  try {
    const today = isoDay(new Date());
    const data = await api("GET", `/api/plan?from=${today}&days=1`);
    const items = data.days[0].items;
    if (items.length === 0) {
      document.getElementById("cook-empty-art").hidden = false;
      text.replaceChildren("Nothing is planned for today. Open a recipe and tap “Start cooking”, or ");
      const a = el("a", "plan some meals");
      a.href = "#/plan";
      text.append(a, ".");
      return;
    }
    text.textContent = items.length === 1
      ? "Today's meal. Cooking mode shows one step at a time in big text."
      : `Today's ${items.length} meals, in this order. When one is done, cooking mode moves on to the next.`;
    for (const it of items) {
      const li = el("li", "", "row");
      li.classList.add("today-row");
      li.dataset.field = fieldOf(it.recipe_id);
      const t = el("div");
      t.append(el("strong", it.title));
      if (it.scale !== 1) t.append(el("span", `Make ${scaleText(it.scale)}`, "meta"));
      li.append(t);
      list.append(li);
    }
    go.hidden = false;
    go.onclick = () => startCooking(items.map((it) => ({ recipe_id: it.recipe_id, scale: it.scale, title: it.title })));
  } catch (err) {
    text.textContent = err.message;
  }
}

function drawQueue() {
  const queue = document.getElementById("cook-queue");
  queue.replaceChildren();
  queue.hidden = cooking.items.length < 2;
  cooking.items.forEach((it, i) => {
    const li = el("li");
    const b = el("button", (i < cooking.index ? "✓ " : "") + it.title, "chip");
    b.type = "button";
    b.setAttribute("aria-current", String(i === cooking.index));
    b.addEventListener("click", () => {
      cooking.index = i;
      cooking.step = 0;
      saveCooking();
      loadCook();
    });
    li.append(b);
    queue.append(li);
    if (i === cooking.index) requestAnimationFrame(() => b.scrollIntoView({ block: "nearest", inline: "center" }));
  });
}

function drawStep() {
  const r = cookRecipe;
  const it = cooking.items[cooking.index];
  const steps = r.steps.length;
  cooking.step = Math.min(Math.max(cooking.step, 0), steps - 1);
  document.getElementById("cook-step").hidden = false;
  document.getElementById("cook-finished").hidden = true;
  document.getElementById("cook-ingredients").hidden = false;
  document.getElementById("cook-count").textContent = cooking.items.length > 1
    ? `Recipe ${cooking.index + 1} of ${cooking.items.length}`
    : "";
  setCookTitle(r.title);
  drawBars(steps, cooking.step);
  setField(String((Number(fieldOf(r.id)) + cooking.step) % FIELDS)); // a new color for every step
  const note = document.getElementById("cook-scale-note");
  note.hidden = it.scale === 1;
  note.textContent = it.scale === 1 ? "" : `Making ${scaleText(it.scale)}. The ingredients are scaled; amounts in the steps are for the original recipe.`;

  const ticked = cooking.ticked[cooking.index] || [];
  const list = document.getElementById("cook-ingredient-list");
  list.replaceChildren(...r.ingredients.map((line, i) => {
    if (isLabel(line)) return labelItem(line);
    const li = el("li");
    const label = el("label", "", "cook-check");
    const box = document.createElement("input");
    box.type = "checkbox";
    box.checked = ticked.includes(i);
    box.addEventListener("change", () => {
      const now = new Set(cooking.ticked[cooking.index] || []);
      if (box.checked) now.add(i); else now.delete(i);
      cooking.ticked[cooking.index] = [...now];
      saveCooking();
    });
    label.append(box, el("span", line));
    li.append(label);
    return li;
  }));

  document.getElementById("cook-step-count").textContent = `Step ${cooking.step + 1} of ${steps}`;
  document.getElementById("cook-step-text").textContent = r.steps[cooking.step];
  const back = document.getElementById("cook-back");
  const next = document.getElementById("cook-next");
  back.disabled = cooking.step === 0 && cooking.index === 0;
  back.setAttribute("aria-label", cooking.step === 0 && cooking.index > 0 ? "Back to the last recipe" : "Back");
  const last = cooking.step === steps - 1;
  const nextUp = cooking.items[cooking.index + 1];
  next.textContent = !last ? "Next step" : nextUp ? `✓ Done, next: ${nextUp.title}` : "✓ Done cooking";
  next.classList.toggle("button-done", last);
}

function setCookTitle(text) {
  const title = document.getElementById("cook-title");
  title.textContent = text;
  poster(title, text, 2);
}

// drawBars shows one bar for each step, filled up to this one.
function drawBars(steps, now) {
  document.getElementById("cook-bars").replaceChildren(...Array.from({ length: steps }, (_, i) =>
    el("span", "", i < now ? "done" : i === now ? "now" : "")));
}

function drawFinished() {
  const last = cooking.items[cooking.items.length - 1];
  drawBars(0, 0);
  setField(fieldOf(last.recipe_id));
  celebrate(document.getElementById("confetti"));
  showFinishedPhoto(cookRecipe && cookRecipe.id === last.recipe_id ? cookRecipe : null);
  document.getElementById("cook-step").hidden = true;
  document.getElementById("cook-finished").hidden = false;
  document.getElementById("cook-ingredients").hidden = true;
  document.getElementById("cook-scale-note").hidden = true;
  document.getElementById("cook-count").textContent = "";
  setCookTitle("All done!");
  document.getElementById("cook-finished-text").textContent = cooking.items.length === 1
    ? `${cooking.items[0].title} is ready. Enjoy your meal!`
    : `All ${cooking.items.length} recipes are ready. Enjoy your meal!`;
  document.getElementById("cook-back").disabled = false;
  document.getElementById("cook-back").setAttribute("aria-label", "Back");
  const next = document.getElementById("cook-next");
  next.textContent = "Finish";
  next.classList.remove("button-done");
}

function cookNext() {
  if (!cooking) return;
  if (cooking.index >= cooking.items.length) {
    cooking = null; // "Finish"
    cookRecipe = null;
    saveCooking();
    location.hash = "#/";
    return;
  }
  if (cookRecipe && cooking.step < cookRecipe.steps.length - 1) {
    cooking.step++;
  } else {
    // This recipe is done: on to the next one in the queue.
    cooking.index++;
    cooking.step = 0;
  }
  saveCooking();
  loadCook();
  window.scrollTo(0, 0);
}

async function cookBack() {
  if (!cooking) return;
  if (cooking.index < cooking.items.length && cooking.step > 0) {
    cooking.step--;
  } else if (cooking.index > 0) {
    // Back into the previous recipe, at its last step.
    cooking.index--;
    cooking.step = 1e9; // drawStep clamps this to the last step
  }
  saveCooking();
  await loadCook();
  saveCooking(); // drawStep clamps the step to the recipe's last one
  window.scrollTo(0, 0);
}

document.getElementById("cook-next").addEventListener("click", cookNext);
document.getElementById("cook-back").addEventListener("click", cookBack);
document.getElementById("cook-stop").addEventListener("click", () => {
  cooking = null;
  cookRecipe = null;
  saveCooking();
  loadCook();
});
document.getElementById("cook-open").addEventListener("click", () => {
  if (!currentRecipe) return;
  startCooking([{ recipe_id: currentRecipe.id, scale: recipeScale, title: currentRecipe.title }]);
});
// Arrow keys step through on a tablet with a keyboard.
document.addEventListener("keydown", (e) => {
  if (currentView !== "cook" || !cooking || e.target.closest("input, textarea, select")) return;
  if (e.key === "ArrowRight") cookNext();
  if (e.key === "ArrowLeft") cookBack();
});

// Keeping the screen awake uses the Screen Wake Lock API. Browsers only
// allow it on a secure (HTTPS) page, so over plain http on a home network
// the app explains instead of failing quietly.
let wakeLock = null;

function awakeSetting() {
  try {
    const v = localStorage.getItem("keepAwake");
    if (["cooking", "always", "never"].includes(v)) return v;
  } catch { /* private mode */ }
  return "cooking";
}

function setAwakeSetting(v) {
  try { localStorage.setItem("keepAwake", v); } catch { /* private mode */ }
  updateWakeLock();
}

function wakeLockProblem() {
  if (!window.isSecureContext) {
    return "Your browser only keeps the screen awake for apps opened over HTTPS. Open Cornmeal through an https:// address (see “Use it over HTTPS” in INSTALL.md) to use this.";
  }
  if (!("wakeLock" in navigator)) return "This browser can't keep the screen awake.";
  return "";
}

async function updateWakeLock() {
  const setting = awakeSetting();
  const want = setting === "always" || (setting === "cooking" && currentView === "cook" && cooking !== null);
  document.getElementById("cook-awake").checked = setting !== "never";
  if (want && !wakeLock && !wakeLockProblem() && document.visibilityState === "visible") {
    try {
      wakeLock = await navigator.wakeLock.request("screen");
      wakeLock.addEventListener("release", () => { wakeLock = null; });
    } catch {
      wakeLock = null; // low battery mode or similar; try again next time
    }
  } else if (!want && wakeLock) {
    const l = wakeLock;
    wakeLock = null;
    l.release().catch(() => {});
  }
  const problem = setting !== "never" ? wakeLockProblem() : "";
  for (const id of ["cook-awake-note", "awake-setting-note"]) {
    const note = document.getElementById(id);
    note.textContent = problem;
    note.hidden = !problem;
  }
}

// The browser drops the lock when the app is hidden; take it back.
document.addEventListener("visibilitychange", () => {
  if (document.visibilityState === "visible") updateWakeLock();
});

document.getElementById("cook-awake").addEventListener("change", (e) => {
  // The switch in cooking mode turns "while cooking" on or off; an
  // "always" setting stays as it is when switched back on.
  setAwakeSetting(e.target.checked ? (awakeSetting() === "always" ? "always" : "cooking") : "never");
});

function showAwakeSetting() {
  const v = awakeSetting();
  for (const r of document.querySelectorAll("#awake-setting input")) r.checked = r.value === v;
  updateWakeLock();
}

document.getElementById("awake-setting").addEventListener("change", (e) => {
  if (e.target.name === "awake") setAwakeSetting(e.target.value);
});
