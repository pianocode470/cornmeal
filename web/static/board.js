// The meal board, on two screens: a week of days you drag recipes onto, and
// Prep Day, a batch of recipes with no date. Loaded before
// app.js, which provides el() and api() by the time any of this runs.
// Server data is always inserted with textContent, never innerHTML.
"use strict";

// isoDay writes a local date as 2026-12-17.
function isoDay(d) {
  const p = (n) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}

function parseDay(s) {
  const [y, m, d] = s.split("-").map(Number);
  return new Date(y, m - 1, d);
}

function addDays(d, n) {
  const out = new Date(d);
  out.setDate(out.getDate() + n);
  return out;
}

// mondayOf returns the Monday on or before d; weeks start on Monday.
function mondayOf(d) {
  const out = new Date(d.getFullYear(), d.getMonth(), d.getDate());
  out.setDate(out.getDate() - ((out.getDay() + 6) % 7));
  return out;
}

// dayName says "Today" and "Tomorrow" when relative is set, and the
// weekday otherwise; the board marks today on its own.
function dayName(s, relative) {
  if (relative) {
    if (s === isoDay(new Date())) return "Today";
    if (s === isoDay(addDays(new Date(), 1))) return "Tomorrow";
  }
  return parseDay(s).toLocaleDateString(undefined, { weekday: "long" });
}

function dateText(s) {
  return parseDay(s).toLocaleDateString(undefined, { day: "numeric", month: "short" });
}

// The server's name for meals planned without a date, and the name people
// see. PREP_NAME is the only place the app spells it, so it's easy to change.
const ANYTIME = "anytime";
const PREP_NAME = "Prep Day";
for (const id of ["shop-switch-anytime", "plan-switch-anytime", "prep-title"]) {
  document.getElementById(id).textContent = PREP_NAME;
}

function dayOption(d) {
  return new Option(d === ANYTIME ? `${PREP_NAME} (no date)` : `${dayName(d, true)}, ${dateText(d)}`, d);
}

function scaleText(n) {
  const glyph = { 0.25: "¼", 0.5: "½", 0.75: "¾" }[n];
  return `${glyph || n}×`;
}

const board = {
  prep: false, // showing Prep Day, not the week
  start: mondayOf(new Date()),
  days: [],
  anytime: [],
  clearing: false, // asking whether to clear the anytime meals
  selected: null, // a recipe tapped on the shelf, waiting for a day
  openItem: 0, // the planned meal whose actions are showing
  landed: 0, // the planned meal just dropped, to settle into its place
  request: 0,
  loading: false,
  saving: Promise.resolve(), // settles once every changed amount is saved
  adding: new Set(), // recipes on their way to Prep Day
};

function openPlan(prep) {
  if (board.prep !== prep) window.scrollTo(0, 0);
  board.prep = prep;
  board.selected = null;
  board.openItem = 0;
  document.getElementById("plan-switch-week").setAttribute("aria-current", String(!prep));
  document.getElementById("plan-switch-anytime").setAttribute("aria-current", String(prep));
  document.getElementById("plan-week-head").hidden = prep;
  document.getElementById("days").hidden = prep;
  document.getElementById("prep-head").hidden = !prep;
  document.getElementById("anytime").hidden = !prep;
  loadPlan();
}

async function loadPlan() {
  loadShelf();
  board.loading = true;
  const status = document.getElementById("plan-status");
  const from = isoDay(board.start);
  const mine = ++board.request;
  const thisWeek = isoDay(mondayOf(new Date())) === from;
  document.getElementById("week-title").textContent = thisWeek
    ? "This week"
    : `Week of ${board.start.toLocaleDateString(undefined, { day: "numeric", month: "long" })}`;
  document.getElementById("week-today").hidden = thisWeek;
  try {
    await board.saving;
    const data = await api("GET", `/api/plan?from=${from}&days=7`);
    if (mine !== board.request) return;
    board.days = data.days;
    board.anytime = data.anytime;
    board.clearing = false;
    board.loading = false;
    status.hidden = true;
    drawBoard();
  } catch (err) {
    if (mine !== board.request) return;
    board.loading = false;
    status.textContent = err.message;
    status.hidden = false;
  }
}

function drawBoard() {
  if (board.prep) drawAnytime();
  else drawDays();
  board.landed = 0;
  drawShelfSelection();
}

function drawAnytime() {
  const items = board.anytime;
  const box = document.getElementById("anytime");
  box.replaceChildren();
  if (!items.length) box.append(el("p", "Nothing here yet. Tap a recipe above to add it.", "empty"));
  box.append(mealList(ANYTIME, items));
  if (items.length) box.append(board.clearing ? clearQuestion() : anytimeActions());
}

function anytimeActions() {
  const row = el("div", "", "button-row anytime-actions");
  const list = el("a", "Grocery list", "button button-small");
  list.href = "#/shop/anytime";
  const clear = el("button", "Clear", "button button-quiet button-small");
  clear.type = "button";
  clear.addEventListener("click", () => {
    board.clearing = true;
    drawAnytime();
  });
  row.append(list, cookButton(board.anytime, `Cook the ${PREP_NAME} recipes`), clear);
  return row;
}

function clearQuestion() {
  const n = board.anytime.length;
  const box = el("div", "", "anytime-actions");
  const row = el("div", "", "button-row");
  const yes = el("button", "Yes, clear", "button button-small");
  yes.type = "button";
  yes.addEventListener("click", () => {
    yes.disabled = true;
    changePlan("DELETE", "/api/plan/anytime");
  });
  const no = el("button", "Keep", "button button-quiet button-small");
  no.type = "button";
  no.addEventListener("click", () => {
    board.clearing = false;
    drawAnytime();
  });
  row.append(yes, no);
  box.append(el("p", `Take ${n === 1 ? "this recipe" : `all ${n} recipes`} off ${PREP_NAME}? Your recipes stay in Recipes.`), row);
  return box;
}

function cookButton(items, label) {
  const cook = el("button", "Cook", "button button-quiet button-small day-cook");
  cook.type = "button";
  cook.setAttribute("aria-label", label);
  cook.addEventListener("click", () => startCooking(items.map((it) => ({ recipe_id: it.recipe_id, scale: it.scale, title: it.title }))));
  return cook;
}

function mealList(day, items) {
  const meals = el("ul", "", "meals");
  meals.dataset.date = day;
  for (const it of items) meals.append(mealRow(it));
  return meals;
}

function addButton(day, items) {
  const add = el("button", "", "add-here");
  add.type = "button";
  if (board.selected) {
    add.textContent = `+ Add ${board.selected.title} here`;
    add.classList.add("ready");
  } else {
    add.textContent = items.length ? "+ Add another" : "+ Add a recipe";
  }
  add.addEventListener("click", () => {
    if (board.selected) {
      addToDay(board.selected.id, day, -1);
    } else {
      const find = document.getElementById("shelf-find");
      find.scrollIntoView({ block: "center" });
      find.focus();
    }
  });
  return add;
}

function drawDays() {
  const list = document.getElementById("days");
  const today = isoDay(new Date());
  list.replaceChildren();
  for (const day of board.days) {
    const li = el("li", "", "day");
    li.dataset.date = day.date;
    if (day.date === today) li.classList.add("today");
    const head = el("div", "", "day-head");
    const h = el("h2");
    h.append(el("span", dayName(day.date), "day-name"), el("span", dateText(day.date), "day-date"));
    if (day.date === today) h.append(el("span", "Today", "today-pill"));
    head.append(h);
    li.append(head);
    if (day.items.length) head.append(cookButton(day.items, `Cook ${dayName(day.date, true)}'s meals`));
    li.append(mealList(day.date, day.items), addButton(day.date, day.items));
    list.append(li);
  }
}

function mealRow(it) {
  const li = el("li", "", "meal");
  li.dataset.id = it.id;
  li.dataset.field = fieldOf(it.recipe_id);
  if (it.id === board.landed) li.classList.add("landed");
  const handle = el("span", "⠿", "drag-handle");
  handle.setAttribute("aria-hidden", "true");
  const link = el("a", "", "meal-title");
  link.href = `#/recipe/${encodeURIComponent(it.recipe_id)}`;
  link.append(el("strong", it.title));
  const meta = [];
  if (it.scale !== 1 && !board.prep) meta.push(`Make ${scaleText(it.scale)}`);
  if (it.ai) meta.push("✨ AI");
  if (meta.length) link.append(el("span", meta.join(" · "), "meta"));
  const more = el("button", "⋯", "meal-more");
  more.type = "button";
  more.setAttribute("aria-label", `Change or remove ${it.title}`);
  more.setAttribute("aria-expanded", String(board.openItem === it.id));
  more.addEventListener("click", () => {
    board.openItem = board.openItem === it.id ? 0 : it.id;
    drawBoard();
  });
  li.append(handle, link);
  if (it.photo) li.append(photoImage(it.recipe_id, it.photo));
  li.append(more);
  if (board.prep) li.append(amountStepper(it));
  if (board.openItem === it.id) li.append(mealActions(it));
  link.addEventListener("contextmenu", (e) => e.preventDefault()); // a hold drags
  link.draggable = false; // or the browser drags the link's address instead
  link.addEventListener("click", (e) => { if (drag.justDropped) e.preventDefault(); });
  makeDraggable(li, handle, { kind: "meal", id: it.id, title: it.title });
  return li;
}

const prepAmounts = [0.5, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12];

// amountStepper is the − 2× + on every Prep Day recipe.
function amountStepper(it) {
  const box = el("div", "", "stepper");
  box.setAttribute("role", "group");
  box.setAttribute("aria-label", `How much ${it.title} to make`);
  const button = (text, label) => {
    const b = el("button", text);
    b.type = "button";
    b.setAttribute("aria-label", label);
    return b;
  };
  const less = button("−", "Make less");
  const more = button("+", "Make more");
  const now = el("span", "", "stepper-now");
  now.setAttribute("role", "status");
  const draw = () => {
    now.textContent = scaleText(it.scale);
    less.disabled = it.scale <= prepAmounts[0];
    more.disabled = it.scale >= prepAmounts[prepAmounts.length - 1];
  };
  // A recipe can arrive here at an in-between amount, like ¾×.
  less.addEventListener("click", () => { setAmount(it, prepAmounts.findLast((n) => n < it.scale)); draw(); });
  more.addEventListener("click", () => { setAmount(it, prepAmounts.find((n) => n > it.scale)); draw(); });
  draw();
  box.append(less, now, more);
  return box;
}

// setAmount saves in the background, one change after another, so quick
// taps can't arrive at the server out of order.
function setAmount(it, scale) {
  it.scale = scale;
  const save = board.saving.then(() => api("PATCH", `/api/plan/${encodeURIComponent(it.id)}`, { scale }));
  board.saving = save.catch(() => {});
  save.catch(async (err) => {
    await loadPlan();
    showPlanError(err);
  });
  if (board.loading) loadPlan(); // the one under way may bring the old amount
}

// mealActions are the tap-only ways to do what dragging does, plus scale
// and remove.
function mealActions(it) {
  const box = el("div", "", "meal-actions");
  const scaleRow = el("div", "", "segmented");
  scaleRow.setAttribute("role", "group");
  scaleRow.setAttribute("aria-label", "How much to make");
  for (const n of [0.5, 1, 2, 3]) {
    const b = el("button", scaleText(n));
    b.type = "button";
    b.setAttribute("aria-pressed", String(it.scale === n));
    b.addEventListener("click", () => changeMeal(it.id, { scale: n }));
    scaleRow.append(b);
  }
  const move = el("select", "", "move-select");
  move.setAttribute("aria-label", "Move to another day");
  move.append(new Option("Move to…", ""));
  if (it.day !== ANYTIME) move.append(dayOption(ANYTIME));
  for (let i = 0; i < 14; i++) {
    const d = isoDay(addDays(board.start, i));
    if (d === it.day) continue;
    move.append(dayOption(d));
  }
  move.addEventListener("change", () => {
    if (move.value) changeMeal(it.id, { day: move.value });
  });
  const remove = el("button", "Remove", "button button-quiet button-small");
  remove.type = "button";
  remove.addEventListener("click", () => {
    remove.disabled = true;
    changePlan("DELETE", `/api/plan/${encodeURIComponent(it.id)}`);
  });
  const row = el("div", "", "button-row");
  row.append(move, remove);
  if (!board.prep) box.append(scaleRow); // Prep Day has it on every recipe
  box.append(row);
  return box;
}

function showPlanError(err) {
  const status = document.getElementById("plan-status");
  status.textContent = err.message;
  status.hidden = false;
}

// changePlan makes one change and shows the board as it is now. An error
// goes up last, because loading the board clears the old one.
async function changePlan(method, path, body) {
  let failed = null;
  try {
    await board.saving;
    await api(method, path, body);
  } catch (err) {
    failed = err;
  }
  await loadPlan();
  if (failed) showPlanError(failed);
}

function changeMeal(id, change) {
  return changePlan("PATCH", `/api/plan/${encodeURIComponent(id)}`, change);
}

function addToDay(recipeId, day, position) {
  board.selected = null;
  return changePlan("POST", "/api/plan", { day, recipe_id: recipeId, position });
}

function onPrep(recipeId) {
  return board.anytime.some((it) => it.recipe_id === recipeId);
}

// addToPrep adds a recipe once; making more of it is what + is for.
async function addToPrep(recipe, position) {
  if (board.adding.has(recipe.id)) return;
  if (onPrep(recipe.id)) {
    document.getElementById("shelf-hint").textContent = `${recipe.title} is already here. Use + to make more of it.`;
    return;
  }
  board.adding.add(recipe.id);
  await addToDay(recipe.id, ANYTIME, position);
  board.adding.delete(recipe.id);
}

// The shelf lists recipes to drag in, favorites first.
let shelfTimer = 0;
let shelfRequest = 0;

async function loadShelf() {
  const list = document.getElementById("shelf");
  const q = document.getElementById("shelf-find").value.trim();
  const params = new URLSearchParams({ sort: "rating" });
  if (q) params.set("q", q);
  const mine = ++shelfRequest;
  try {
    const data = await api("GET", `/api/recipes?${params}`);
    if (mine !== shelfRequest) return;
    list.replaceChildren();
    if (data.recipes.length === 0) {
      list.append(el("li", q ? `No recipes match “${q}”.` : "Add some recipes first, then plan them here.", "muted shelf-empty"));
    }
    for (const r of data.recipes) {
      const li = el("li");
      const chip = el("button", "", "chip chip-recipe");
      chip.dataset.field = fieldOf(r.id);
      chip.append(r.title);
      chip.type = "button";
      chip.dataset.id = r.id;
      chip.addEventListener("click", () => {
        if (drag.justDropped) return;
        if (board.prep) {
          addToPrep(r, -1);
          return;
        }
        board.selected = board.selected && board.selected.id === r.id ? null : { id: r.id, title: r.title };
        drawBoard();
      });
      chip.addEventListener("contextmenu", (e) => e.preventDefault());
      makeDraggable(chip, null, { kind: "recipe", id: r.id, title: r.title });
      li.append(chip);
      list.append(li);
    }
    drawShelfSelection();
  } catch (err) {
    if (mine === shelfRequest) list.replaceChildren(el("li", err.message, "error"));
  }
}

function drawShelfSelection() {
  for (const chip of document.querySelectorAll("#shelf .chip")) {
    const on = board.prep ? onPrep(Number(chip.dataset.id)) : board.selected && String(board.selected.id) === chip.dataset.id;
    chip.setAttribute("aria-pressed", String(Boolean(on)));
  }
  let hint = "Hold a recipe and drag it onto a day, or tap it and then tap a day.";
  if (board.prep) hint = "Tap a recipe to add it.";
  else if (board.selected) hint = `Now tap “Add ${board.selected.title} here” on a day.`;
  document.getElementById("shelf-hint").textContent = hint;
}

document.getElementById("shelf-find").addEventListener("input", () => {
  clearTimeout(shelfTimer);
  shelfTimer = setTimeout(loadShelf, 250);
});
document.getElementById("shelf-find").addEventListener("keydown", (e) => {
  if (e.key === "Enter") e.target.blur();
});
document.getElementById("week-prev").addEventListener("click", () => {
  board.start = addDays(board.start, -7);
  loadPlan();
});
document.getElementById("week-next").addEventListener("click", () => {
  board.start = addDays(board.start, 7);
  loadPlan();
});
document.getElementById("week-today").addEventListener("click", () => {
  board.start = mondayOf(new Date());
  loadPlan();
});

// Dragging works with fingers and mice through pointer events. On touch,
// a recipe must be held for a moment first, so swiping still scrolls;
// the ⠿ handle on a planned meal starts at once.
const drag = { item: null, source: null, ghost: null, marker: null, x: 0, y: 0, scroller: 0, justDropped: false };
const holdMs = 280;

function makeDraggable(node, handle, item) {
  node.addEventListener("pointerdown", (e) => {
    if (e.button !== 0 || drag.item) return;
    const fromHandle = handle && handle.contains(e.target);
    const control = e.target.closest("button, select, .meal-actions");
    // A meal can be dragged by its name too, but never by its menu or buttons.
    if (!fromHandle && control && control !== node) return;
    const startX = e.clientX;
    const startY = e.clientY;
    let timer = 0;
    const begin = () => {
      cleanup();
      startDrag(node, item, startX, startY);
    };
    const move = (m) => {
      if (m.pointerId !== e.pointerId) return;
      const far = Math.hypot(m.clientX - startX, m.clientY - startY) > 8;
      if (far && e.pointerType === "touch") cleanup(); // a swipe: let it scroll
      else if (far) begin(); // a mouse moving with its button down
    };
    const end = (m) => { if (m.pointerId === e.pointerId) cleanup(); };
    const cleanup = () => {
      clearTimeout(timer);
      node.classList.remove("pressed");
      document.removeEventListener("pointermove", move);
      document.removeEventListener("pointerup", end);
      document.removeEventListener("pointercancel", end);
    };
    if (fromHandle) {
      e.preventDefault();
      return begin();
    }
    node.classList.add("pressed"); // it answers the finger before the hold is over
    if (e.pointerType === "touch") timer = setTimeout(begin, holdMs);
    // On the page, not the card: a quick mouse is off the card before it moves twice.
    document.addEventListener("pointermove", move);
    document.addEventListener("pointerup", end);
    document.addEventListener("pointercancel", end);
  });
}

function startDrag(node, item, x, y) {
  drag.item = item;
  drag.source = node;
  drag.ghost = dragGhost(node, x, y);
  drag.marker = el("li", "", "drop-marker");
  document.body.append(drag.ghost);
  document.body.classList.add("dragging");
  node.classList.add("drag-source");
  buzz(25);
  moveDrag(x, y);
  document.addEventListener("pointermove", onDragMove);
  document.addEventListener("pointerup", endDrag);
  document.addEventListener("pointercancel", cancelDrag);
  document.addEventListener("keydown", escDrag);
  drag.scroller = requestAnimationFrame(autoScroll);
}

// dragGhost is a copy of the card itself, held where it was grabbed, so it
// looks like the card was picked up off the page.
function dragGhost(node, x, y) {
  const at = node.getBoundingClientRect();
  const card = node.cloneNode(true);
  for (const extra of card.querySelectorAll(".meal-actions, .stepper")) extra.remove();
  card.classList.remove("pressed", "landed");
  card.style.width = `${node.offsetWidth + 1}px`; // offsetWidth can round down, which would cut the name
  const ghost = el("div", "", "drag-ghost");
  if (node.closest(".days")) ghost.classList.add("days"); // cards look different in the week's columns
  ghost.setAttribute("aria-hidden", "true");
  ghost.style.left = `${at.left - x}px`;
  // A card with its menu open is much taller than its copy.
  ghost.style.top = `${Math.max(at.top - y, -80)}px`;
  ghost.append(card);
  return ghost;
}

// buzz is a small tap felt in the hand, on phones that can.
function buzz(ms) {
  if (navigator.vibrate) navigator.vibrate(ms);
}

function onDragMove(e) {
  e.preventDefault();
  moveDrag(e.clientX, e.clientY);
}

// Stop the page from scrolling under a finger that is dragging.
document.addEventListener("touchmove", (e) => {
  if (drag.item && e.cancelable) e.preventDefault();
}, { passive: false });

function moveDrag(x, y) {
  drag.x = x;
  drag.y = y;
  drag.ghost.style.transform = `translate(${x}px, ${y}px)`;
  const under = document.elementFromPoint(x, y);
  const day = under && under.closest(".day");
  drag.ghost.classList.toggle("nowhere", !day);
  if (day && !day.classList.contains("drop-target")) buzz(8);
  for (const d of document.querySelectorAll(".day.drop-target")) if (d !== day) d.classList.remove("drop-target");
  if (!day) {
    drag.marker.remove();
    return;
  }
  day.classList.add("drop-target");
  const meals = day.querySelector(".meals");
  const before = [...meals.querySelectorAll(".meal:not(.drag-source)")].find((m) => {
    const r = m.getBoundingClientRect();
    return y < r.top + r.height / 2;
  });
  if (before) meals.insertBefore(drag.marker, before);
  else meals.append(drag.marker);
}

// autoScroll scrolls while a finger rests near the top or bottom edge.
function autoScroll() {
  if (!drag.item) return;
  const edge = 90;
  const top = 150; // the header and the shelf
  if (drag.y < top) window.scrollBy(0, -Math.ceil((top - drag.y) / 6));
  else if (drag.y > innerHeight - edge) window.scrollBy(0, Math.ceil((drag.y - (innerHeight - edge)) / 6));
  if (drag.y < top || drag.y > innerHeight - edge) moveDrag(drag.x, drag.y);
  drag.scroller = requestAnimationFrame(autoScroll);
}

function endDrag() {
  const item = drag.item;
  const marker = drag.marker;
  const meals = marker.parentElement;
  let position = -1;
  if (meals) position = [...meals.children].filter((c) => c.classList.contains("meal") && !c.classList.contains("drag-source")).indexOf(marker.nextElementSibling);
  // Put it down right away; the server's answer draws the board again.
  if (meals && item.kind === "meal") {
    marker.replaceWith(drag.source);
    board.landed = item.id;
  }
  stopDrag();
  if (!meals) return;
  buzz(15);
  if (position < 0) position = -1; // the end of the day
  const day = meals.dataset.date;
  // A drag ends in a click on the thing dragged; don't treat it as a tap.
  drag.justDropped = true;
  setTimeout(() => { drag.justDropped = false; }, 50);
  if (item.kind === "recipe" && day === ANYTIME) addToPrep(item, position);
  else if (item.kind === "recipe") addToDay(item.id, day, position);
  else changeMeal(item.id, { day, position });
}

function cancelDrag() {
  stopDrag();
}

function escDrag(e) {
  if (e.key === "Escape") stopDrag();
}

function stopDrag() {
  cancelAnimationFrame(drag.scroller);
  document.removeEventListener("pointermove", onDragMove);
  document.removeEventListener("pointerup", endDrag);
  document.removeEventListener("pointercancel", cancelDrag);
  document.removeEventListener("keydown", escDrag);
  if (drag.ghost) drag.ghost.remove();
  if (drag.marker) drag.marker.remove();
  if (drag.source) drag.source.classList.remove("drag-source");
  for (const d of document.querySelectorAll(".day.drop-target")) d.classList.remove("drop-target");
  document.body.classList.remove("dragging");
  drag.item = drag.source = drag.ghost = drag.marker = null;
}

// "Add to meal plan" on a recipe: pick a day from the next two weeks.
function resetPlanForm() {
  document.getElementById("plan-form").hidden = true;
  document.getElementById("plan-open").hidden = false;
  document.getElementById("plan-form-status").hidden = true;
}

document.getElementById("plan-open").addEventListener("click", () => {
  const select = document.getElementById("plan-day");
  select.replaceChildren();
  for (let i = 0; i < 14; i++) select.append(dayOption(isoDay(addDays(new Date(), i))));
  select.append(dayOption(ANYTIME));
  document.getElementById("plan-form").hidden = false;
  document.getElementById("plan-open").hidden = true;
  select.focus();
});
document.getElementById("plan-cancel").addEventListener("click", resetPlanForm);
document.getElementById("plan-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  const status = document.getElementById("plan-form-status");
  const day = document.getElementById("plan-day").value;
  status.hidden = false;
  status.className = "muted";
  try {
    await api("POST", "/api/plan", { day, recipe_id: currentRecipe.id, scale: recipeScale });
    status.textContent = "";
    const link = el("a", "Open the meal plan");
    link.href = day === ANYTIME ? "#/plan/anytime" : "#/plan";
    if (day !== ANYTIME) link.addEventListener("click", () => { board.start = mondayOf(parseDay(day)); });
    const scaled = recipeScale === 1 ? "" : ` (${scaleText(recipeScale)})`;
    const name = day === ANYTIME ? PREP_NAME : dayName(day, true);
    status.append(`Added to ${["Today", "Tomorrow"].includes(name) ? name.toLowerCase() : name}${scaled}. `, link);
  } catch (err) {
    status.textContent = err.message;
    status.className = "error";
  }
});
