// Importing PDFs from this device, picked with Browse or the + button, or
// dragged onto the Recipes screen. The server checks each one, saves a copy
// into the recipes folder and reads it right away when it can. The originals
// are never touched.
"use strict";

const UPLOAD_INPUTS = ["upload-input", "browse-input"];
const MAX_PDF_BYTES = 50 * 1024 * 1024;

// uploadSummary says how a pick of several PDFs went. Each result has a name
// and one of recipe (its id), known (already imported) or problem (why not);
// skipped counts the PDFs that were never sent.
function uploadSummary(results, skipped) {
  const added = results.filter((r) => r.recipe).length;
  const known = results.filter((r) => r.known).length;
  const problems = results.filter((r) => r.problem);
  const lines = [];
  if (added) lines.push(added === 1 ? "1 recipe added." : `${added} recipes added.`);
  if (known) lines.push(known === 1 ? "1 PDF was already imported." : `${known} PDFs were already imported.`);
  for (const r of problems) lines.push(`${r.name}: ${r.problem}`);
  if (skipped) {
    lines.push(`Cornmeal can't be reached, so ${skipped === 1 ? "1 PDF wasn't" : `${skipped} PDFs weren't`} imported. Please try again.`);
  }
  return { text: lines.join("\n"), error: problems.length > 0 || skipped > 0 };
}

// uploadOne sends one PDF. It throws only when the server can't be reached.
async function uploadOne(file) {
  const name = file.name;
  // A dragged folder also ends up here, and it can't be sent at all.
  if (file.type !== "application/pdf" && !/\.pdf$/i.test(name)) return { name, problem: "That isn't a PDF. Only PDFs can be imported." };
  if (file.size > MAX_PDF_BYTES) return { name, problem: "That PDF is larger than 50 MB." };
  const form = new FormData();
  form.append("file", file);
  const res = await fetch("/api/imports", { method: "POST", body: form, credentials: "same-origin" });
  let data = {};
  try { data = await res.json(); } catch { /* empty body */ }
  if (res.status === 409) return { name, known: true };
  if (!res.ok) return { name, problem: data.error || "The import didn't work. Please try again." };
  if (data.recipe_id) return { name, recipe: data.recipe_id };
  return { name, problem: data.reason || "No recipe could be read from that PDF." };
}

async function uploadPDFs(files) {
  if (files.length === 0 || uploading) return;
  const status = document.getElementById("upload-status");
  const inputs = UPLOAD_INPUTS.map((id) => document.getElementById(id));
  status.hidden = true;
  uploading = true;
  for (const input of inputs) input.disabled = true;

  const results = [];
  let skipped = 0;
  try {
    for (const [i, file] of files.entries()) {
      showProgress(files.length === 1 ? `Importing ${file.name}…` : `Importing ${i + 1} of ${files.length}: ${file.name}…`, i, files.length);
      // Browse is at the bottom of the screen and the progress bar at the top.
      if (i === 0) document.getElementById("import-progress").scrollIntoView({ block: "center" });
      results.push(await uploadOne(file));
    }
  } catch {
    skipped = files.length - results.length;
  } finally {
    uploading = false;
    showProgress("");
    for (const input of inputs) {
      input.disabled = false;
      input.value = ""; // so the same file can be picked again
    }
  }

  const summary = uploadSummary(results, skipped);
  status.textContent = summary.text;
  status.className = summary.error ? "error" : "muted";
  status.hidden = false;
  if (files.length === 1 && results.length === 1 && results[0].recipe) {
    if (onHome()) location.hash = `#/recipe/${encodeURIComponent(results[0].recipe)}`;
    return;
  }
  loadFiles();
}

// Files can be dropped anywhere on the Recipes screen. Everywhere else a
// dropped file is refused, because the browser would leave Cornmeal to open it.
const dragsFiles = (e) => Boolean(e.dataTransfer) && [...e.dataTransfer.types].includes("Files");
const canDrop = () => state.signed_in && onHome() && !uploading;

// The browser keeps saying "dragover" while files hang over the page. When it
// goes quiet without a drop, as when Esc ends the drag, the hint goes away.
let dropHintTimer = 0;

function showDropHint(on) {
  clearTimeout(dropHintTimer);
  if (on) dropHintTimer = setTimeout(showDropHint, 1000, false);
  document.getElementById("drop-hint").hidden = !on;
}

function filesOver(e) {
  if (!dragsFiles(e)) return; // text dragged into a box, for example
  e.preventDefault();
  const ok = canDrop();
  e.dataTransfer.dropEffect = ok ? "copy" : "none";
  showDropHint(ok);
}

function filesLeave(e) {
  if (!e.relatedTarget) showDropHint(false); // out of the window, not just onto another part of the page
}

function filesDropped(e) {
  showDropHint(false);
  if (!dragsFiles(e)) return;
  e.preventDefault();
  if (canDrop()) uploadPDFs([...e.dataTransfer.files]);
}
