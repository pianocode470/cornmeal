// Deleting recipes. Delete puts a recipe in the trash, where it can be put
// back; from there it is deleted forever, by a person or by the server after
// 30 days. Both steps ask first. Server data is always inserted with
// textContent, never innerHTML.
"use strict";

const PDF_STAYS = "The PDF in your recipes folder isn't touched.";

// trashWarning is what the popup says before a recipe goes to the trash.
function trashWarning(title) {
  return {
    title: `Move “${title}” to the trash?`,
    text: `It also comes off your meal plan and grocery lists. You can put it back for 30 days. After that, it's deleted forever. ${PDF_STAYS}`,
    yes: "Move to trash",
  };
}

// foreverWarning is what the popup says before recipes are gone for good.
function foreverWarning(titles) {
  const one = titles.length === 1;
  return {
    title: one ? `Delete “${titles[0]}” forever?` : `Delete all ${titles.length} recipes in the trash forever?`,
    text: `This can't be undone. ${one ? "The recipe and its photo are" : "The recipes and their photos are"} gone for good. ${PDF_STAYS}`,
    yes: "Delete forever",
    forever: true,
  };
}

// timeLeft says when a recipe in the trash is deleted forever.
function timeLeft(expiresAt, now) {
  const days = Math.ceil((new Date(expiresAt) - now) / 86400000);
  if (days <= 0) return "Will be deleted forever within the hour";
  return `Will be deleted forever in ${days === 1 ? "1 day" : `${days} days`}`;
}

// askDelete shows a warning. Only the button that says what happens runs act;
// if that fails, the popup stays open and says why.
let deleteAct = null;

function askDelete(warning, act) {
  deleteAct = act;
  document.getElementById("delete-ask-title").textContent = warning.title;
  document.getElementById("delete-ask-text").textContent = warning.text;
  document.getElementById("delete-error").hidden = true;
  const yes = document.getElementById("delete-yes");
  yes.textContent = warning.yes;
  yes.classList.toggle("button-danger", Boolean(warning.forever));
  yes.classList.toggle("button-quiet", !warning.forever);
  document.getElementById("delete-ask").showModal();
}

// The note on the Recipes screen after a delete, with Undo. It stays until
// that screen is left.
let trashed = null;

function drawTrashed() {
  document.getElementById("trashed").hidden = !trashed;
  document.getElementById("trashed-text").textContent = trashed ? `“${trashed.title}” is in the trash.` : "";
}

function forgetTrashed() {
  trashed = null;
  drawTrashed();
}

function showTrashCount(n) {
  document.getElementById("trash-count").textContent = n ? plural(n, "recipe", "recipes") : "Empty";
}

const restoreRecipe = (id) => api("POST", `/api/trash/${encodeURIComponent(id)}/restore`);

let trashRequest = 0; // so a slow, older answer never replaces a newer one

async function loadTrash() {
  const mine = ++trashRequest;
  const status = document.getElementById("trash-status");
  const list = document.getElementById("trash-list");
  const empty = document.getElementById("trash-empty");
  status.className = "muted";
  try {
    const { recipes } = await api("GET", "/api/trash");
    if (mine !== trashRequest) return;
    status.textContent = recipes.length ? "" : "The trash is empty.";
    status.hidden = recipes.length > 0;
    empty.hidden = recipes.length < 2; // one recipe has its own button
    empty.onclick = () => askForever(recipes);
    list.replaceChildren(...recipes.map(trashRow));
  } catch (err) {
    if (mine !== trashRequest) return;
    trashProblem(err);
  }
}

function trashProblem(err) {
  const status = document.getElementById("trash-status");
  status.textContent = err.message;
  status.className = "error";
  status.hidden = false;
}

function trashRow(r) {
  const li = el("li", "", "row trash-row");
  if (r.photo) li.append(photoImage(r.id, r.photo));
  const text = el("div", "", "trash-text");
  text.append(el("strong", r.title), el("span", timeLeft(r.expires_at, new Date()), "meta"));
  const back = el("button", "Put back", "button button-small");
  back.type = "button";
  back.setAttribute("aria-label", `Put back ${r.title}`);
  back.addEventListener("click", async () => {
    back.disabled = true;
    try {
      await restoreRecipe(r.id);
      loadTrash();
    } catch (err) {
      back.disabled = false;
      trashProblem(err);
    }
  });
  const gone = el("button", "Delete forever", "button button-quiet button-small");
  gone.type = "button";
  gone.setAttribute("aria-label", `Delete ${r.title} forever`);
  gone.addEventListener("click", () => askForever([r]));
  const buttons = el("div", "", "button-row");
  buttons.append(back, gone);
  li.append(text, buttons);
  return li;
}

function askForever(recipes) {
  askDelete(foreverWarning(recipes.map((r) => r.title)), async () => {
    await api("POST", "/api/trash/delete", { ids: recipes.map((r) => r.id) });
    loadTrash();
  });
}

function wireTrash() {
  const ask = document.getElementById("delete-ask");
  const yes = document.getElementById("delete-yes");
  const error = document.getElementById("delete-error");
  document.getElementById("delete-no").addEventListener("click", () => ask.close());
  yes.addEventListener("click", async () => {
    yes.disabled = true;
    error.hidden = true;
    try {
      await deleteAct();
      ask.close();
    } catch (err) {
      error.textContent = err.message;
      error.hidden = false;
    } finally {
      yes.disabled = false;
    }
  });
  document.getElementById("recipe-delete").addEventListener("click", () => {
    const r = currentRecipe;
    if (!r) return;
    askDelete(trashWarning(r.title), async () => {
      await api("DELETE", `/api/recipes/${encodeURIComponent(r.id)}`);
      trashed = { id: r.id, title: r.title };
      location.hash = "#/";
    });
  });
  document.getElementById("trashed-undo").addEventListener("click", async () => {
    const r = trashed;
    if (!r) return;
    try {
      await restoreRecipe(r.id);
      location.hash = `#/recipe/${encodeURIComponent(r.id)}`;
    } catch (err) {
      document.getElementById("trashed-text").textContent = err.message;
    }
  });
}

if (typeof document !== "undefined") wireTrash();
