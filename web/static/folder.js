// The recipes folder in Settings. Computer installs can move to another
// folder, but only in a browser on that computer; a container's folder is
// set where the container is.
"use strict";

// folderView says which parts of the section fit this session.
function folderView(session) {
  const known = Boolean(session.recipes_dir);
  return {
    change: known && Boolean(session.recipes_change),
    browse: known && Boolean(session.recipes_change && session.recipes_browse),
    elsewhere: known && !session.recipes_change,
    fixed: Boolean(session.signed_in) && !known,
  };
}

// drawFolder also closes the form, so Settings never opens half-edited.
function drawFolder(session) {
  const v = folderView(session);
  document.getElementById("folder-change").hidden = !v.change;
  document.getElementById("folder-browse").hidden = !v.browse;
  document.getElementById("folder-elsewhere").hidden = !v.elsewhere;
  document.getElementById("folder-fixed").hidden = !v.fixed;
  document.getElementById("folder-form").hidden = true;
}

function folderStatus(text, isError) {
  const status = document.getElementById("folder-status");
  status.textContent = text;
  status.className = isError ? "error" : "muted";
  status.hidden = !text;
}

function wireFolder() {
  const input = document.getElementById("folder-input");
  const change = document.getElementById("folder-change");
  const browse = document.getElementById("folder-browse");
  const save = document.getElementById("folder-save");

  change.addEventListener("click", () => {
    input.value = state.recipes_dir;
    folderStatus("");
    change.hidden = true;
    document.getElementById("folder-form").hidden = false;
    input.focus();
  });
  document.getElementById("folder-cancel").addEventListener("click", () => {
    folderStatus("");
    drawFolder(state);
    change.focus();
  });
  window.addEventListener("hashchange", () => {
    folderStatus("");
    drawFolder(state);
  });

  // The server opens the computer's own folder window, since a web page
  // can't see the computer's folders.
  browse.addEventListener("click", async () => {
    browse.disabled = true;
    folderStatus("");
    try {
      const out = await api("POST", "/api/recipes-folder/browse");
      if (out.picked) input.value = out.recipes_dir;
    } catch (err) {
      folderStatus(err.message, true);
    } finally {
      browse.disabled = false;
    }
  });

  document.getElementById("folder-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    save.disabled = true;
    folderStatus("");
    try {
      const out = await api("PUT", "/api/recipes-folder", { recipes_dir: input.value });
      state.recipes_dir = out.recipes_dir;
      document.getElementById("recipes-folder-path").textContent = out.recipes_dir;
      drawFolder(state);
      folderStatus("Changed. New PDFs in this folder are being imported now, and show up under Recipes.");
    } catch (err) {
      folderStatus(err.message, true);
    } finally {
      save.disabled = false;
    }
  });
}

if (typeof document !== "undefined") wireFolder();
