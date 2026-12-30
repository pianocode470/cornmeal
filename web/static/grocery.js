// Grocery lists: one for the meal board's week, one for its Prep Day,
// or one for a single recipe. Ticks are saved on the server so everyone at home shares them.
// Server data is always inserted with textContent, never innerHTML.
"use strict";

const shop = { list: "", path: "", data: null, recipe: 0, anytime: false, request: 0 };

function hideTicked() {
  try { return localStorage.getItem("hideTicked") === "1"; } catch { return false; }
}

// loadGroceries shows one recipe's list when given a recipe, the anytime
// meals' list when anytime is set, and the week's list otherwise.
async function loadGroceries({ recipe: recipeId, scale, anytime = false } = {}) {
  const status = document.getElementById("shop-status");
  const one = Boolean(recipeId);
  shop.recipe = one ? Number(recipeId) : 0;
  shop.anytime = anytime;
  document.getElementById("shop-week").hidden = one;
  document.getElementById("shop-one").hidden = !one;
  document.getElementById("shop-switch").hidden = one;
  document.getElementById("shop-switch-week").setAttribute("aria-current", String(!anytime));
  document.getElementById("shop-switch-anytime").setAttribute("aria-current", String(anytime));
  document.getElementById("shop-prev").hidden = anytime;
  document.getElementById("shop-next").hidden = anytime;
  document.getElementById("shop-copy").hidden = true;
  shop.data = null;
  showLeft([]);
  showExport();
  document.getElementById("shop-hide").setAttribute("aria-pressed", String(hideTicked()));
  document.getElementById("shop-hide").textContent = hideTicked() ? "Show ticked" : "Hide ticked";
  let path;
  if (one) {
    const params = new URLSearchParams({ recipe: recipeId });
    if (scale) params.set("scale", scale);
    path = `/api/grocery?${params}`;
    document.getElementById("shop-back").href = `#/recipe/${encodeURIComponent(recipeId)}`;
  } else if (anytime) {
    path = "/api/grocery?from=anytime";
    document.getElementById("shop-week-title").textContent = `Groceries for ${PREP_NAME}`;
    document.getElementById("shop-today").hidden = true;
  } else {
    const from = isoDay(board.start);
    path = `/api/grocery?from=${from}`;
    const thisWeek = isoDay(mondayOf(new Date())) === from;
    document.getElementById("shop-week-title").textContent = thisWeek
      ? "This week's groceries"
      : `Groceries, week of ${board.start.toLocaleDateString(undefined, { day: "numeric", month: "long" })}`;
    document.getElementById("shop-today").hidden = thisWeek;
  }
  const mine = ++shop.request;
  status.hidden = false;
  status.textContent = "Loading…";
  try {
    await board.saving; // an amount changed a moment ago in Plan
    const data = await api("GET", path);
    if (mine !== shop.request) return;
    shop.data = data;
    shop.path = path;
    shop.list = data.list;
    status.hidden = true;
    drawGroceries();
    resumeSent();
  } catch (err) {
    if (mine !== shop.request) return;
    status.textContent = err.message;
    document.getElementById("shop-list").replaceChildren();
  }
}

function drawGroceries() {
  const data = shop.data;
  const box = document.getElementById("shop-list");
  const forText = document.getElementById("shop-for");
  const actions = document.querySelector(".shop-actions");
  box.replaceChildren();
  showExport();
  showLeft(data.items);
  if (shop.recipe) {
    document.getElementById("shop-title").textContent = `Groceries for ${data.recipes[0]}`;
    const scale = location.hash.split("/")[4];
    forText.textContent = scale && scale !== "1" ? `For ${scaleText(Number(scale))} the recipe.` : "";
  } else if (data.recipes.length === 0) {
    forText.textContent = "";
  } else {
    forText.textContent = `For ${data.recipes.length === 1 ? "1 recipe" : `${data.recipes.length} recipes`} ${shop.anytime ? `on ${PREP_NAME}` : "on your meal plan"}: ${data.recipes.join(", ")}.`;
  }
  actions.hidden = data.items.length === 0;
  if (data.items.length === 0) {
    const p = el("p", "", "empty");
    if (shop.recipe) {
      p.textContent = "This recipe has no ingredients.";
    } else if (shop.anytime) {
      p.append(`Nothing on ${PREP_NAME} yet. `);
      const a = el("a", "Add some recipes");
      a.href = "#/plan/anytime";
      p.append(a, " to batch cook, no date needed, and their ingredients show up here, added together.");
    } else {
      p.append("Nothing planned this week yet. ");
      const a = el("a", "Plan some meals");
      a.href = "#/plan";
      p.append(a, " and their ingredients show up here, added together.");
    }
    box.append(p);
    return;
  }
  const hide = hideTicked();
  const many = data.recipes.length > 1;
  let shown = 0;
  for (const section of data.sections) {
    const items = data.items.filter((it) => it.section === section && !(hide && it.checked));
    if (items.length === 0) continue;
    const part = el("section", "", "shop-section"); // kept in one piece where the list has columns
    part.append(sectionHead(section, data.items.filter((it) => it.section === section && !it.checked).length));
    const ul = el("ul", "", "shop-items");
    for (const it of items) {
      const li = el("li");
      const label = el("label", "", it.checked ? "shop-item checked" : "shop-item");
      if (it === shop.justTicked) label.classList.add("pop");
      const box2 = document.createElement("input");
      box2.type = "checkbox";
      box2.checked = it.checked;
      box2.addEventListener("change", () => tick(it, box2.checked));
      const text = el("span", "", "shop-text");
      text.append(el("span", it.text));
      const note = itemNote(it, many);
      if (note) text.append(el("span", note, "meta"));
      label.append(box2, text);
      li.append(label);
      ul.append(li);
      shown++;
    }
    part.append(ul);
    box.append(part);
  }
  if (shown === 0) box.append(el("p", "Everything's ticked off. Tap “Show ticked” to see the list.", "empty"));
}

// showLeft is the big count at the top of the list. It goes away with no
// list to count.
function showLeft(items) {
  const count = document.getElementById("shop-left");
  count.hidden = document.getElementById("shop-meter").hidden = items.length === 0;
  const left = items.filter((it) => !it.checked).length;
  count.textContent = left ? `${left} to go` : "All done!";
  setMeter("shop-meter", items.length - left, items.length);
}

// itemNote is the small line under an item: how much the recipes use of
// it, so people can check what's at home, and which recipes.
function itemNote(it, withRecipes) {
  const parts = it.need ? [`Need ${it.need}`] : [];
  if (withRecipes && it.recipes.length) parts.push(it.recipes.join(", "));
  return parts.join(" · ");
}

// plainItem is an item as one line of plain text.
function plainItem(it) {
  return it.need ? `${it.text} (need ${it.need})` : it.text;
}

async function tick(it, checked) {
  it.checked = checked;
  shop.justTicked = checked ? it : null;
  drawGroceries(); // show it right away; undo if the server says no
  try {
    await api("PUT", "/api/grocery/checks", { list: shop.list, key: it.key, checked });
  } catch (err) {
    it.checked = !checked;
    drawGroceries();
    const status = document.getElementById("shop-status");
    status.textContent = err.message;
    status.hidden = false;
  }
}

function groceryTitle() {
  return shop.recipe ? `Groceries for ${shop.data.recipes[0]}` : document.getElementById("shop-week-title").textContent;
}

// shareText is the unticked items as plain text, by section.
function shareText() {
  const data = shop.data;
  const lines = [groceryTitle()];
  for (const section of data.sections) {
    const items = data.items.filter((it) => it.section === section && !it.checked);
    if (items.length === 0) continue;
    lines.push("", section);
    for (const it of items) lines.push(`- ${plainItem(it)}`);
  }
  return lines.join("\n");
}

document.getElementById("shop-share").addEventListener("click", async () => {
  if (!shop.data) return;
  const text = shareText();
  // Sharing and the clipboard only work over HTTPS; otherwise show the
  // text to copy by hand.
  if (navigator.share) {
    try {
      await navigator.share({ text });
      return;
    } catch (err) {
      if (err.name === "AbortError") return;
    }
  }
  if (navigator.clipboard && window.isSecureContext) {
    try {
      await navigator.clipboard.writeText(text);
      const status = document.getElementById("shop-status");
      status.textContent = "Copied. Paste it into a message or your notes.";
      status.hidden = false;
      return;
    } catch { /* fall through to the text box */ }
  }
  const copy = document.getElementById("shop-copy");
  const area = document.getElementById("shop-copy-text");
  area.value = text;
  copy.hidden = false;
  area.focus();
  area.select();
});

document.getElementById("shop-hide").addEventListener("click", () => {
  const on = !hideTicked();
  try { localStorage.setItem("hideTicked", on ? "1" : "0"); } catch { /* private mode */ }
  document.getElementById("shop-hide").setAttribute("aria-pressed", String(on));
  document.getElementById("shop-hide").textContent = on ? "Show ticked" : "Hide ticked";
  if (shop.data) drawGroceries();
});

document.getElementById("shop-clear").addEventListener("click", async () => {
  if (!shop.list) return;
  try {
    await api("DELETE", `/api/grocery/checks?list=${encodeURIComponent(shop.list)}`);
  } catch (err) {
    const status = document.getElementById("shop-status");
    status.textContent = err.message;
    status.hidden = false;
  }
  if (shop.data) {
    for (const it of shop.data.items) it.checked = false;
    drawGroceries();
  }
});

// The week arrows move the meal board too, so both show the same week.
document.getElementById("shop-prev").addEventListener("click", () => {
  board.start = addDays(board.start, -7);
  loadGroceries();
});
document.getElementById("shop-next").addEventListener("click", () => {
  board.start = addDays(board.start, 7);
  loadGroceries();
});
document.getElementById("shop-today").addEventListener("click", () => {
  board.start = mondayOf(new Date());
  loadGroceries();
});

document.getElementById("shop-open").addEventListener("click", () => {
  if (!currentRecipe) return;
  location.hash = `#/shop/recipe/${encodeURIComponent(currentRecipe.id)}/${recipeScale}`;
});
