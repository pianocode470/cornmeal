// Placeholder client. The real app (Preact) replaces this later.
// Server data is always inserted with textContent, never innerHTML.
"use strict";

const views = ["loading", "setup", "signin", "forgot", "home", "recipe", "plan", "shop", "store", "cook", "settings", "about"];
let state = { setup_needed: false, signed_in: false };
let licensesLoaded = false;
let reachable = false; // the server has answered since this page opened
let currentView = "loading"; // the screen showing, for the screen wake lock
let tonightField = "0"; // the color at the top of the Recipes screen

function show(id) {
  for (const v of views) document.getElementById(v).hidden = v !== id;
  currentView = id;
  document.body.dataset.view = id;
  // A recipe and cooking mode pick their own color once they've loaded.
  if (id !== "recipe" && id !== "cook") setField({ home: tonightField, shop: "list", store: "list" }[id] || "plain");
  updateWakeLock();
  drawIncoming();
  drawUpdateNotice();
  document.getElementById("settings-link").hidden = !state.signed_in;
  // The tab bar shows where you are; a recipe belongs to the Recipes tab.
  const tabs = document.getElementById("tabs");
  tabs.hidden = !state.signed_in || state.setup_needed;
  document.body.classList.toggle("has-tabs", !tabs.hidden);
  // On plain http a pull-to-refresh with no signal would lose the page.
  document.documentElement.classList.toggle("no-pull", id === "store");
  const current = { recipe: "home", store: "shop" }[id] || id;
  for (const a of tabs.querySelectorAll("a")) {
    if (a.dataset.tab === current) a.setAttribute("aria-current", "page");
    else a.removeAttribute("aria-current");
  }
}

// route picks the screen: setup and sign-in come first, then the hash.
// Store mode is the exception: its list is on this device, so it opens
// without the server, and is all there is while the server can't be reached.
function route() {
  const path = location.hash.replace(/^#/, "") || "/";
  if (path === "/store" || (!reachable && currentView === "store")) {
    openStore();
    return show("store");
  }
  if (!reachable) return; // still connecting
  if (state.setup_needed) return show("setup");
  if (path === "/about") {
    if (!licensesLoaded) {
      licensesLoaded = true;
      loadLicenses();
    }
    return show("about");
  }
  if (!state.signed_in) {
    if (path !== "/forgot") return show("signin");
    drawForgot(state);
    return show("forgot");
  }
  if (path === "/settings") {
    document.getElementById("kitchen-input").value = state.household_name || "";
    document.getElementById("kitchen-status").hidden = true;
    const loaded = Promise.allSettled([loadDevices(), loadBackups(), loadUpdate()]);
    showAwakeSetting();
    document.getElementById("recipes-folder").hidden = !state.recipes_dir;
    document.getElementById("recipes-folder-path").textContent = state.recipes_dir || "";
    show("settings");
    loaded.then(jumpToUpdates); // once nothing above it grows any more
    return;
  }
  if (path === "/plan" || path === "/plan/anytime") {
    openPlan(path === "/plan/anytime");
    return show("plan");
  }
  if (path === "/cook") {
    loadCook();
    return show("cook");
  }
  const shop = path.match(/^\/shop(?:\/(anytime)|\/recipe\/(\d+)(?:\/([\d.]+))?)?$/);
  if (shop) {
    loadGroceries({ anytime: Boolean(shop[1]), recipe: shop[2], scale: shop[3] });
    return show("shop");
  }
  const m = path.match(/^\/recipe\/(\d+)$/);
  if (m) {
    loadRecipe(m[1]);
    if (currentView !== "recipe") window.scrollTo(0, 0); // not as far down as the list was
    return show("recipe");
  }
  document.getElementById("home-title").textContent = state.household_name || "Your kitchen";
  loadTonight();
  loadRecipes();
  loadFiles();
  show("home");
}

// loadTonight puts today's planned meal at the top of the Recipes screen.
async function loadTonight() {
  let items = [];
  try {
    const data = await api("GET", `/api/plan?from=${isoDay(new Date())}&days=1`);
    items = data.days[0].items;
  } catch { /* the recipes below say what's wrong */ }
  const first = items[0];
  const title = document.getElementById("tonight-title");
  const cook = document.getElementById("tonight-cook");
  document.getElementById("tonight-label").textContent = !first ? "Nothing planned today" : items.length > 1 ? `Today, plus ${items.length - 1} more` : "Today";
  if (first) {
    const a = el("a", first.title);
    a.href = `#/recipe/${encodeURIComponent(first.recipe_id)}`;
    title.replaceChildren(a);
    cook.onclick = () => startCooking(items.map((it) => ({ recipe_id: it.recipe_id, scale: it.scale, title: it.title })));
  } else {
    title.textContent = "What’s cooking?";
  }
  poster(title, title.textContent);
  cook.hidden = !first;
  document.getElementById("tonight-plan").hidden = Boolean(first);
  document.getElementById("tonight-art").hidden = Boolean(first);
  document.getElementById("tonight-photo").replaceChildren(...(first && first.photo ? [photoImage(first.recipe_id, first.photo)] : []));
  tonightField = first ? fieldOf(first.recipe_id) : "1";
  if (currentView === "home") setField(tonightField);
}

async function api(method, path, body) {
  const res = await fetch(path, {
    method,
    headers: body ? { "Content-Type": "application/json" } : {},
    body: body ? JSON.stringify(body) : undefined,
    credentials: "same-origin",
  });
  let data = {};
  if (res.status !== 204) {
    try { data = await res.json(); } catch { /* empty body */ }
  }
  if (!res.ok) throw new Error(data.error || "Something went wrong. Please try again.");
  return data;
}

async function refreshSession() {
  const session = await api("GET", "/api/session");
  // A shop's Wi-Fi sign-in page can answer in the server's place.
  if (typeof session.signed_in !== "boolean") throw new Error("Can't reach the server.");
  state = session;
  reachable = true;
  showRecipesFolder();
  route();
  if (state.signed_in) loadUpdate(); // a notice when one is ready
  checkIncoming();
}

// connect looks for the server, but gives up after a few seconds: away
// from home a request can hang for minutes. With a store list to show
// instead, it gives up sooner.
function connect() {
  return Promise.race([
    refreshSession(),
    new Promise((_, no) => setTimeout(() => no(new Error("Can't reach the server.")), storeList ? 2500 : 8000)),
  ]);
}

// showRecipesFolder adds the recipes folder to setup on a computer install.
// In a container, or on another device, the server sends no folder.
function showRecipesFolder() {
  const box = document.getElementById("setup-recipes");
  const input = document.getElementById("setup-recipes-dir");
  const has = state.setup_needed && typeof state.recipes_dir === "string";
  box.hidden = !has;
  input.disabled = !has; // a disabled field isn't sent
  if (has && !input.value) input.value = state.recipes_dir;
  document.getElementById("setup-browse").hidden = !(has && state.recipes_browse);
  drawFolder(state);
}

// The Browse button opens the computer's own folder window. The server
// shows it, since a web page can't see the computer's folders.
document.getElementById("setup-browse").addEventListener("click", async (e) => {
  const button = e.currentTarget;
  const form = document.getElementById("setup-form");
  const error = form.querySelector(".error");
  button.disabled = true;
  error.hidden = true;
  try {
    const out = await api("POST", "/api/setup/browse");
    if (out.picked) document.getElementById("setup-recipes-dir").value = out.recipes_dir;
  } catch (err) {
    error.textContent = err.message;
    error.hidden = false;
  } finally {
    button.disabled = false;
  }
});

function guessDeviceName() {
  const ua = navigator.userAgent;
  if (/Android/i.test(ua)) return /Mobile/i.test(ua) ? "Android phone" : "Android tablet";
  if (/iPhone/i.test(ua)) return "iPhone";
  if (/iPad/i.test(ua)) return "iPad";
  if (/Mac/i.test(ua)) return "Mac";
  if (/Windows/i.test(ua)) return "Windows computer";
  return "Computer";
}

// showPassword shows or hides the password box an eye button belongs to.
function showPassword(eye, shown) {
  document.getElementById(eye.dataset.shows).type = shown ? "text" : "password";
  eye.setAttribute("aria-pressed", String(shown));
}

for (const eye of document.querySelectorAll(".eye")) {
  eye.addEventListener("click", () => showPassword(eye, eye.getAttribute("aria-pressed") !== "true"));
}

// checkPasswordAgain catches a typo before it becomes the household's
// password. The second box has no name, so it is never sent.
function checkPasswordAgain(form) {
  const again = form.querySelector(".password-again");
  if (!again || again.value === form.elements.password.value) return "";
  again.setAttribute("aria-invalid", "true");
  again.focus();
  return "The two passwords don't match. Tap the eye to see what you typed.";
}

// requireFields marks empty required fields, moves to the first one and
// says what is missing. It returns "" when everything is filled in.
function requireFields(form) {
  let first = null;
  for (const input of form.querySelectorAll("input[required]")) {
    const missing = input.value.trim() === "";
    input.setAttribute("aria-invalid", String(missing));
    if (missing && !first) first = input;
  }
  if (!first) return "";
  first.focus();
  return "Fill in the boxes outlined in red.";
}

// wireForm sends a form that ends in being signed in. body can change what
// is sent.
function wireForm(id, path, body = (fields) => fields) {
  const form = document.getElementById(id);
  const error = form.querySelector(".error");
  const button = form.querySelector('button[type="submit"]');
  form.elements.device_name.value = guessDeviceName();
  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    error.hidden = true;
    const problem = requireFields(form) || checkPasswordAgain(form);
    if (problem) {
      error.textContent = problem;
      error.hidden = false;
      return;
    }
    button.disabled = true;
    try {
      await api("POST", path, body(Object.fromEntries(new FormData(form))));
      form.reset();
      form.querySelectorAll(".eye").forEach((eye) => showPassword(eye, false));
      form.elements.device_name.value = guessDeviceName();
      location.hash = "#/";
      await refreshSession();
    } catch (err) {
      error.textContent = err.message;
      error.hidden = false;
    } finally {
      button.disabled = false;
    }
  });
}

// isLabel spots a label inside an ingredient list, like "For the sauce:".
function isLabel(line) {
  return /^[^\d¼½¾⅓⅔⅛⅜⅝⅞].*:$/.test(line);
}

// labelItem shows a label as a small heading. The colon stays in the saved
// recipe: it's how the grocery list knows to skip the line.
function labelItem(line) {
  return el("li", line.replace(/\s*:$/, ""), "part");
}

// amountItem shows an ingredient with its amount in bold.
function amountItem(line) {
  const li = el("li");
  const n = amountEnd(line);
  if (n) li.append(el("strong", line.slice(0, n)));
  li.append(line.slice(n));
  return li;
}

function el(tag, text, className) {
  const node = document.createElement(tag);
  if (text) node.textContent = text;
  if (className) node.className = className;
  return node;
}

function when(iso) {
  return new Date(iso).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
}

async function loadDevices() {
  const list = document.getElementById("devices");
  list.replaceChildren(el("li", "Loading…", "row muted"));
  try {
    const data = await api("GET", "/api/devices");
    list.replaceChildren();
    for (const d of data.devices) {
      const li = el("li", "", "row");
      const text = el("div");
      text.append(el("strong", d.device_name + (d.current ? " (this device)" : "")));
      text.append(el("span", `Last used ${when(d.last_seen_at)}`, "meta"));
      li.append(text);
      if (!d.current) {
        const b = el("button", "Sign out", "button button-small button-quiet");
        b.type = "button";
        b.addEventListener("click", async () => {
          b.disabled = true;
          try {
            await api("DELETE", `/api/devices/${encodeURIComponent(d.id)}`);
            li.remove();
          } catch (err) {
            b.disabled = false;
            list.prepend(el("li", err.message, "row error"));
          }
        });
        li.append(b);
      }
      list.append(li);
    }
  } catch (err) {
    list.replaceChildren(el("li", err.message, "row error"));
  }
}

async function loadBackups() {
  const status = document.getElementById("backup-status");
  try {
    const data = await api("GET", "/api/backups");
    if (data.backups.length === 0) {
      status.textContent = "No backup yet. The first one is made shortly after the server starts.";
      return;
    }
    const newest = data.backups[0];
    const size = newest.size < 1048576 ? `${Math.max(1, Math.round(newest.size / 1024))} KB` : `${(newest.size / 1048576).toFixed(1)} MB`;
    status.textContent = `Last backup ${when(newest.taken_at)} (${size}). ${data.backups.length} kept in the backups folder.`;
  } catch (err) {
    status.textContent = err.message;
  }
}

// recipesRequest counts list requests so a slow, older search never
// replaces the results of a newer one.
let recipesRequest = 0;

async function loadRecipes() {
  const status = document.getElementById("recipes-status");
  const list = document.getElementById("recipes");
  const q = document.getElementById("find-input").value.trim();
  const sort = document.getElementById("sort-select").value;
  const params = new URLSearchParams({ sort });
  if (q) params.set("q", q);
  const mine = ++recipesRequest;
  try {
    const data = await api("GET", `/api/recipes?${params}`);
    if (mine !== recipesRequest) return;
    list.replaceChildren();
    if (data.recipes.length === 0) {
      status.textContent = q
        ? `No recipes match “${q}”. Try part of a word, an ingredient, or a step.`
        : "No recipes yet. Tap + to add a recipe PDF, or drop PDFs into your recipes folder and tap “Import now”.";
      status.hidden = false;
      return;
    }
    status.hidden = true;
    for (const r of data.recipes) {
      const li = el("li");
      const a = el("a", "", "row-link recipe-link");
      a.href = `#/recipe/${encodeURIComponent(r.id)}`;
      li.dataset.field = fieldOf(r.id);
      a.append(poster(el("strong", r.title), r.title));
      if (r.photo) a.prepend(photoImage(r.id, r.photo));
      const tags = el("span", "", "tags");
      if (r.rating) {
        const stars = el("span", `★ ${r.rating}`, "star-chip");
        stars.setAttribute("role", "img");
        stars.setAttribute("aria-label", `${r.rating} of 5 stars`);
        tags.append(stars);
      }
      if (r.servings) tags.append(el("span", `Serves ${r.servings}`));
      if (r.ai) tags.append(el("span", "✨ AI", "ai-chip"));
      if (tags.childElementCount) a.append(tags);
      li.append(a);
      list.append(li);
    }
  } catch (err) {
    if (mine !== recipesRequest) return;
    status.textContent = err.message;
    status.hidden = false;
  }
}

// Search as you type, after a short pause so each key isn't a request.
let findTimer = 0;
document.getElementById("find-input").addEventListener("input", () => {
  clearTimeout(findTimer);
  findTimer = setTimeout(loadRecipes, 250);
});
document.getElementById("find-form").addEventListener("submit", (e) => {
  e.preventDefault();
  clearTimeout(findTimer);
  loadRecipes();
  document.getElementById("find-input").blur(); // close the phone keyboard
});
document.getElementById("sort-select").addEventListener("change", () => {
  try { localStorage.setItem("recipeSort", document.getElementById("sort-select").value); } catch { /* private mode */ }
  loadRecipes();
});
try {
  const saved = localStorage.getItem("recipeSort");
  if (["newest", "rating", "name"].includes(saved)) document.getElementById("sort-select").value = saved;
} catch { /* private mode */ }

// showStars draws the rating buttons. Tapping the current rating clears it.
function showStars(r) {
  const box = document.getElementById("recipe-stars");
  box.replaceChildren();
  for (let n = 1; n <= 5; n++) {
    const b = el("button", n <= r.rating ? "★" : "☆", n <= r.rating ? "star on" : "star");
    b.type = "button";
    b.setAttribute("aria-label", n === 1 ? "1 star" : `${n} stars`);
    b.setAttribute("aria-pressed", String(n === r.rating));
    b.addEventListener("click", () => rate(r, n === r.rating ? 0 : n));
    box.append(b);
  }
}

async function rate(r, stars) {
  const before = r.rating;
  r.rating = stars;
  showStars(r); // show it right away; undo if the server says no
  try {
    await api("PUT", `/api/recipes/${encodeURIComponent(r.id)}/rating`, { stars });
  } catch {
    r.rating = before;
    showStars(r);
  }
}

function fileStatusText(f) {
  if (f.reason) return f.reason;
  return f.status === "waiting" ? "Waiting to be read" : "Couldn't be imported";
}

const plural = (n, one, many) => `${n} ${n === 1 ? one : many}`;

// showProgress draws the import bar. Without a total, or with a single
// file, there is no useful fraction, so the bar just moves.
function showProgress(text, done, total) {
  const bar = document.getElementById("import-progress-bar");
  document.getElementById("import-progress").hidden = !text;
  document.getElementById("import-progress-text").textContent = text;
  if (total > 1) {
    bar.max = total;
    bar.value = done;
  } else {
    bar.removeAttribute("value");
  }
}

function showImportProgress(p) {
  if (!p.scanning) showProgress("");
  else if (p.total === 0) showProgress("Looking in your recipes folder…");
  else if (p.done >= p.total) showProgress("Finishing up…", p.done, p.total);
  else showProgress(`Importing ${p.done + 1} of ${p.total}${p.file ? `: ${p.file}` : ""}`, p.done, p.total);
}

// importSummary says what Import now did, in a sentence or two.
function importSummary(p) {
  if (p.folder_error) return "Couldn't open your recipes folder. Check that it's still there.";
  const out = [];
  if (p.added) out.push(`Added ${plural(p.added, "recipe", "recipes")}.`);
  if (p.rejected) out.push(`${plural(p.rejected, "PDF", "PDFs")} couldn't be imported.`);
  if (p.too_big) out.push(`Skipped ${plural(p.too_big, "PDF", "PDFs")} larger than 50 MB.`);
  if (p.copying) out.push(`${plural(p.copying, "PDF is", "PDFs are")} still being copied and will be imported shortly.`);
  if (p.rejected) out.push("See Recipe files below the list.");
  return out.join(" ") || "No new PDFs in your recipes folder.";
}

// showCounts says how many recipes are in, and how many PDFs need a person.
function showCounts(recipes, files) {
  const todo = files.filter((f) => f.status !== "waiting").length;
  document.getElementById("recipe-count").hidden = recipes === 0 && todo === 0;
  document.getElementById("recipe-count-done").textContent = `${plural(recipes, "recipe", "recipes")} imported`;
  const link = document.getElementById("recipe-count-todo");
  link.hidden = todo === 0;
  link.textContent = plural(todo, "PDF needs attention", "PDFs need attention");
}

const onHome = () => ["", "/"].includes(location.hash.replace(/^#/, ""));

let filesTimer = 0; // the next check for progress
let filesRequest = 0; // counts requests, so an older answer never wins
let filesShown = ""; // what the list shows, to leave it alone when unchanged
let recipesShown = -1; // recipe count when the recipe list was last loaded
let importAsked = false; // Import now was tapped here and hasn't finished
let uploading = false; // the bar is showing an upload

// loadFiles shows files that aren't recipes yet, the counts and the
// progress bar, then checks again: often while something is being imported,
// and now and then otherwise, so recipes from the folder appear by themselves.
async function loadFiles() {
  clearTimeout(filesTimer);
  const mine = ++filesRequest;
  let next = 15000;
  try {
    const data = await api("GET", "/api/imports");
    if (mine !== filesRequest) return;
    const p = data.progress;
    if (p.scanning) next = 700;

    showFiles(data.files);
    showCounts(data.recipe_count, data.files);
    if (recipesShown !== -1 && recipesShown !== data.recipe_count) loadRecipes();
    recipesShown = data.recipe_count;
    if (!uploading) showImportProgress(p);
    document.getElementById("import-now").disabled = p.scanning;

    const note = document.getElementById("upload-status");
    if (importAsked && !p.scanning) {
      importAsked = false;
      note.textContent = importSummary(p);
      note.className = p.folder_error ? "error" : "muted";
      note.hidden = false;
    }
  } catch {
    if (mine !== filesRequest) return;
    if (!uploading) showProgress("");
    document.getElementById("import-now").disabled = false;
  }
  clearTimeout(filesTimer);
  filesTimer = setTimeout(checkFiles, next);
}

// checkFiles is loadFiles for the timer: it rests while nobody is looking.
function checkFiles() {
  if (state.signed_in && onHome() && !document.hidden) loadFiles();
}
document.addEventListener("visibilitychange", checkFiles);

function showFiles(files) {
  const now = JSON.stringify(files);
  if (now === filesShown) return;
  filesShown = now;
  const list = document.getElementById("files");
  list.replaceChildren();
  for (const f of files) {
    const li = el("li", "", "row");
    const text = el("div");
    text.append(el("strong", f.name));
    text.append(el("span", fileStatusText(f), "meta"));
    li.append(text);
    list.append(li);
  }
  document.getElementById("files-section").hidden = files.length === 0;
}

document.getElementById("recipe-count-todo").addEventListener("click", () => {
  document.getElementById("files-section").scrollIntoView({ block: "center" });
});

document.getElementById("import-now").addEventListener("click", async (e) => {
  const button = e.currentTarget;
  const note = document.getElementById("upload-status");
  button.disabled = true;
  note.hidden = true;
  showProgress("Looking in your recipes folder…");
  try {
    await api("POST", "/api/imports/scan");
    importAsked = true;
  } catch (err) {
    button.disabled = false;
    showProgress("");
    note.textContent = err.message;
    note.className = "error";
    note.hidden = false;
    return;
  }
  loadFiles();
});

// currentRecipe is the recipe on screen, unscaled, so the edit form can
// fill itself in; recipeScale is how much of it to make.
let currentRecipe = null;
let recipeScale = 1;

async function loadRecipe(id) {
  const status = document.getElementById("recipe-status");
  const body = document.getElementById("recipe-body");
  if (!currentRecipe || String(currentRecipe.id) !== String(id)) recipeScale = 1;
  body.hidden = true;
  status.hidden = false;
  status.textContent = "Loading…";
  try {
    const r = await api("GET", `/api/recipes/${encodeURIComponent(id)}`);
    currentRecipe = r;
    showRecipe(r);
    if (recipeScale !== 1) await scaleRecipe(recipeScale);
    status.hidden = true;
    body.hidden = false;
  } catch (err) {
    status.textContent = err.message;
  }
}

function showRecipe(r) {
  closeEdit();
  resetPlanForm();
  const title = document.getElementById("recipe-title");
  title.textContent = r.title;
  poster(title, r.title, 4);
  closePhotos();
  showRecipePhoto(r);
  if (currentView === "recipe") setField(fieldOf(r.id));
  const original = document.getElementById("recipe-original");
  original.textContent = r.original_title ? `Originally: ${r.original_title}` : "";
  original.hidden = !r.original_title;
  showStars(r);
  const badge = document.getElementById("recipe-ai");
  badge.hidden = !r.ai;
  badge.open = false;
  document.getElementById("recipe-steps").replaceChildren(...r.steps.map((t) => el("li", t)));
  showAmounts(r);
  const pdf = document.getElementById("recipe-pdf");
  pdf.hidden = !r.has_pdf;
  pdf.href = `/api/recipes/${encodeURIComponent(r.id)}/pdf`;
  const source = document.getElementById("recipe-source");
  source.replaceChildren();
  source.hidden = true;
  // Only plain web links are made clickable; anything else could run code.
  if (/^https?:\/\//i.test(r.source_url)) {
    const a = el("a", r.source_url);
    a.href = r.source_url;
    a.rel = "noopener noreferrer";
    a.target = "_blank";
    source.append("Source: ", a);
    source.hidden = false;
  }
}

// showAmounts fills in the parts that change with the scale.
function showAmounts(r) {
  const servings = document.getElementById("recipe-servings");
  servings.textContent = r.servings ? `Serves ${r.servings}` : "";
  servings.hidden = !r.servings;
  document.getElementById("recipe-ingredients").replaceChildren(...r.ingredients.map((t) => (isLabel(t) ? labelItem(t) : amountItem(t))));
  for (const b of document.querySelectorAll("#scale button")) {
    b.setAttribute("aria-pressed", String(Number(b.dataset.scale) === recipeScale));
  }
  const note = document.getElementById("scale-note");
  note.hidden = recipeScale === 1;
  note.textContent = recipeScale === 1 ? "" : `Amounts in the steps are for the original recipe. Use the ${scaleLabel(recipeScale)} amounts from the ingredients list.`;
}

// On a computer the ingredients stay in view beside the steps. app.css needs
// their height, so a list taller than the window can still be read to its end.
new ResizeObserver(([box]) => {
  box.target.style.setProperty("--tall", `${Math.ceil(box.contentRect.height)}px`);
}).observe(document.getElementById("ingredients-side"));

function scaleLabel(n) {
  return n === 0.5 ? "½×" : `${n}×`;
}

// scaleRecipe asks the server for the amounts at another scale. The
// server does the arithmetic so the grocery list adds up the same way.
async function scaleRecipe(n) {
  if (!currentRecipe) return;
  recipeScale = n;
  if (n === 1) return showAmounts(currentRecipe);
  try {
    const r = await api("GET", `/api/recipes/${encodeURIComponent(currentRecipe.id)}?scale=${n}`);
    if (recipeScale === n) showAmounts(r);
  } catch (err) {
    recipeScale = 1;
    showAmounts(currentRecipe);
    document.getElementById("scale-note").textContent = err.message;
    document.getElementById("scale-note").hidden = false;
  }
}

document.getElementById("scale").addEventListener("click", (e) => {
  const b = e.target.closest("button[data-scale]");
  if (b) scaleRecipe(Number(b.dataset.scale));
});

function openEdit() {
  const r = currentRecipe;
  if (!r) return;
  document.getElementById("edit-title").value = r.title;
  const original = document.getElementById("edit-original");
  original.textContent = r.original_title ? `The PDF calls it “${r.original_title}”.` : "";
  original.hidden = !r.original_title;
  document.getElementById("edit-reset-title").hidden = !r.original_title;
  document.getElementById("edit-servings").value = r.servings;
  document.getElementById("edit-ingredients").value = r.ingredients.join("\n");
  document.getElementById("edit-steps").value = r.steps.join("\n");
  document.getElementById("edit-source").value = r.source_url;
  document.getElementById("edit-error").hidden = true;
  document.getElementById("recipe-view").hidden = true;
  document.getElementById("edit-form").hidden = false;
  window.scrollTo(0, 0);
  document.getElementById("edit-title").focus();
}

function closeEdit() {
  document.getElementById("edit-form").hidden = true;
  document.getElementById("recipe-view").hidden = false;
}

function lines(id) {
  return document.getElementById(id).value.split("\n").map((l) => l.trim()).filter(Boolean);
}

document.getElementById("edit-open").addEventListener("click", openEdit);
document.getElementById("edit-cancel").addEventListener("click", () => {
  closeEdit();
  window.scrollTo(0, 0);
});
document.getElementById("edit-reset-title").addEventListener("click", () => {
  document.getElementById("edit-title").value = currentRecipe.original_title;
});
document.getElementById("edit-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  const error = document.getElementById("edit-error");
  const button = e.submitter || e.target.querySelector("button[type=submit]");
  error.hidden = true;
  const body = {
    title: document.getElementById("edit-title").value.trim(),
    servings: document.getElementById("edit-servings").value.trim(),
    source_url: document.getElementById("edit-source").value.trim(),
    ingredients: lines("edit-ingredients"),
    steps: lines("edit-steps"),
  };
  if (!body.title) {
    error.textContent = "Give the recipe a name.";
    error.hidden = false;
    return;
  }
  button.disabled = true;
  try {
    const r = await api("PUT", `/api/recipes/${encodeURIComponent(currentRecipe.id)}`, body);
    currentRecipe = r;
    recipeScale = 1;
    showRecipe(r);
    window.scrollTo(0, 0);
  } catch (err) {
    error.textContent = err.message;
    error.hidden = false;
  } finally {
    button.disabled = false;
  }
});

document.getElementById("kitchen-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  const status = document.getElementById("kitchen-status");
  const name = document.getElementById("kitchen-input").value.trim();
  status.hidden = false;
  status.className = "muted";
  if (!name) {
    status.textContent = "Please enter a kitchen name.";
    status.className = "error";
    return;
  }
  try {
    const data = await api("PATCH", "/api/household", { name });
    state.household_name = data.name;
    document.getElementById("kitchen-input").value = data.name;
    status.textContent = "Saved.";
  } catch (err) {
    status.textContent = err.message;
    status.className = "error";
  }
});

// uploadPDF sends a chosen PDF. The server checks it, saves a copy into
// the recipes folder and reads it right away when it can.
async function uploadPDF(file) {
  const status = document.getElementById("upload-status");
  const input = document.getElementById("upload-input");
  status.hidden = false;
  status.className = "muted";
  if (file.size > 50 * 1024 * 1024) {
    status.textContent = "That PDF is larger than 50 MB.";
    status.className = "error";
    return;
  }
  status.hidden = true;
  uploading = true;
  showProgress(`Importing ${file.name}…`);
  input.disabled = true;
  const form = new FormData();
  form.append("file", file);
  try {
    const res = await fetch("/api/imports", { method: "POST", body: form, credentials: "same-origin" });
    let data = {};
    try { data = await res.json(); } catch { /* empty body */ }
    if (!res.ok) throw new Error(data.error || "The import didn't work. Please try again.");
    if (data.recipe_id) {
      status.textContent = "Recipe added.";
      location.hash = `#/recipe/${encodeURIComponent(data.recipe_id)}`;
    } else {
      status.textContent = data.reason || "No recipe could be read from that PDF.";
      status.className = "error";
      loadFiles();
    }
  } catch (err) {
    status.textContent = err.message;
    status.className = "error";
  } finally {
    uploading = false;
    showProgress("");
    status.hidden = false;
    input.disabled = false;
    input.value = "";
  }
}

async function loadVersion() {
  try {
    const data = await api("GET", "/api/version");
    document.getElementById("version").textContent = data.version;
  } catch {
    document.getElementById("version").textContent = "unknown";
  }
}

async function loadLicenses() {
  const status = document.getElementById("licenses-status");
  const list = document.getElementById("licenses");
  try {
    const data = await api("GET", "/api/licenses");
    for (const c of data.components) {
      const li = el("li");
      const details = el("details");
      const summary = el("summary", c.name);
      let kind = c.kind === "build" ? "used to build the app" : "included in the app";
      if (c.part_of) kind = `bundled in ${c.part_of}`;
      summary.append(el("span", `${c.version} · ${c.license} · ${kind}`, "meta"));
      details.append(summary);
      if (c.url && c.url.startsWith("https://")) {
        const p = el("p", "", "link-row");
        const a = el("a", c.url);
        a.href = c.url;
        a.rel = "noopener noreferrer";
        a.target = "_blank";
        p.append(a);
        details.append(p);
      }
      if (c.text) details.append(el("pre", c.text));
      if (c.notices) details.append(el("pre", c.notices));
      if (c.part_of && !c.text) details.append(el("p", `License text is included with ${c.part_of}.`, "link-row"));
      li.append(details);
      list.append(li);
    }
    status.textContent = `${data.components.length} components`;
  } catch {
    status.textContent = "Could not load the licenses list.";
  }
}

document.getElementById("signout").addEventListener("click", async () => {
  try { await api("POST", "/api/signout"); } catch { /* signed out anyway */ }
  finishStore(); // the list on this device goes too
  location.hash = "#/";
  await refreshSession();
});

document.getElementById("upload-input").addEventListener("change", (e) => {
  const file = e.target.files[0];
  if (file) uploadPDF(file);
});

wireForm("setup-form", "/api/setup");
wireForm("signin-form", "/api/signin");
wireForm("forgot-form", "/api/password-reset", (fields) => ({ ...fields, sign_out_all: document.getElementById("forgot-all").checked }));
window.addEventListener("hashchange", route);
if (location.hash === "#/store") route(); // no need to wait for the server
connect().catch(() => {
  if (reachable) return;
  if (storeList) {
    location.hash = "#/store";
    openStore();
    show("store");
    return;
  }
  document.getElementById("loading").replaceChildren(el("p", "Can't reach the server. Check that it's running.", "error"));
});
loadVersion();
