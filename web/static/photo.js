// Recipe photos: showing them, and the Change photo panel. A recipe with no
// photo is a color block with its name; see look.js.
"use strict";

// photoImage is a recipe's photo on a round plate. If the file is gone the
// picture takes itself away, and the color block is back.
function photoImage(recipeId, photo) {
  const img = document.createElement("img");
  img.className = "photo";
  img.alt = ""; // the name next to it says what it is
  img.draggable = false;
  img.loading = "lazy";
  img.addEventListener("error", () => img.remove());
  // A new photo has a new name, so an old one is never shown from memory.
  img.src = `/api/recipes/${encodeURIComponent(recipeId)}/photo?v=${encodeURIComponent(photo)}`;
  return img;
}

function showRecipePhoto(r) {
  document.getElementById("recipe-photo").replaceChildren(...(r.photo ? [photoImage(r.id, r.photo)] : []));
  document.getElementById("photo-open-label").textContent = r.photo ? "Change photo" : "Add photo";
}

function closePhotos() {
  document.getElementById("photo-form").hidden = true;
}

function photoMessage(id, text, error) {
  const status = document.getElementById(id);
  status.textContent = text;
  status.className = error ? "error" : "muted";
  status.hidden = !text;
}

// openPhotos offers the photos in the recipe's PDF, the person's own, and none.
async function openPhotos() {
  const r = currentRecipe;
  const form = document.getElementById("photo-form");
  const choices = document.getElementById("photo-choices");
  choices.replaceChildren();
  form.hidden = false;
  photoMessage("photo-status", "Looking for photos in the PDF…");
  form.scrollIntoView({ block: "start", behavior: "smooth" });
  try {
    const data = await api("GET", `/api/recipes/${encodeURIComponent(r.id)}/pdf-photos`);
    if (currentRecipe !== r) return;
    drawChoices(r, data);
  } catch (err) {
    photoMessage("photo-status", err.message, true);
  }
}

function drawChoices(r, data) {
  const base = `/api/recipes/${encodeURIComponent(r.id)}`;
  const choices = document.getElementById("photo-choices");
  const choice = (label, src, body, now) => {
    const b = el("button", "", "photo-choice");
    b.type = "button";
    b.setAttribute("aria-label", label);
    if (now) b.setAttribute("aria-pressed", "true");
    if (src) {
      const img = document.createElement("img");
      img.alt = "";
      img.loading = "lazy";
      img.src = src;
      img.addEventListener("error", () => b.remove());
      b.append(img);
    } else {
      b.append("No photo");
    }
    b.addEventListener("click", () => choosePhoto(r, body));
    return b;
  };
  choices.replaceChildren();
  if (data.own) choices.append(choice("Your photo", `${base}/photo/own`, { use: "own" }, data.showing === "own"));
  for (let n = 0; n < data.count; n++) {
    choices.append(choice(`Photo ${n + 1} from the PDF`, `${base}/pdf-photos/${n}`, { use: "pdf", n }));
  }
  choices.append(choice("No photo", "", { use: "none" }, data.showing === "none"));
  photoMessage("photo-status", data.count ? "" : "There are no photos in this recipe's PDF. You can add your own.");
}

function setPhoto(r, photo) {
  r.photo = photo;
  if (currentRecipe === r) showRecipePhoto(r);
}

async function choosePhoto(r, body) {
  photoMessage("photo-status", "Changing the photo…");
  try {
    const data = await api("PUT", `/api/recipes/${encodeURIComponent(r.id)}/photo`, body);
    setPhoto(r, data.photo);
    closePhotos();
    window.scrollTo({ top: 0, behavior: "smooth" });
  } catch (err) {
    photoMessage("photo-status", err.message, true);
  }
}

// smallJPEG turns any photo the phone can show into a JPEG of a sensible
// size, the right way up. It also leaves out where the photo was taken.
async function smallJPEG(file) {
  const edge = 1600;
  let bitmap;
  try {
    bitmap = await createImageBitmap(file, { imageOrientation: "from-image" });
  } catch {
    throw new Error("That photo can't be opened here. Try another one, or take a new photo.");
  }
  const scale = Math.min(1, edge / Math.max(bitmap.width, bitmap.height));
  const canvas = document.createElement("canvas");
  canvas.width = Math.max(1, Math.round(bitmap.width * scale));
  canvas.height = Math.max(1, Math.round(bitmap.height * scale));
  const draw = canvas.getContext("2d");
  draw.fillStyle = "#fff"; // see-through pictures go on white
  draw.fillRect(0, 0, canvas.width, canvas.height);
  draw.drawImage(bitmap, 0, 0, canvas.width, canvas.height);
  bitmap.close();
  const blob = await new Promise((done) => { canvas.toBlob(done, "image/jpeg", 0.88); });
  if (!blob) throw new Error("That photo couldn't be prepared. Please try again.");
  return blob;
}

// addPhoto saves a person's own photo for a recipe and returns its name.
async function addPhoto(recipeId, file) {
  const res = await fetch(`/api/recipes/${encodeURIComponent(recipeId)}/photo`, {
    method: "POST",
    headers: { "Content-Type": "image/jpeg" },
    body: await smallJPEG(file),
    credentials: "same-origin",
  });
  let data = {};
  try { data = await res.json(); } catch { /* empty body */ }
  if (!res.ok) throw new Error(data.error || "The photo didn't save. Please try again.");
  return data.photo;
}

document.getElementById("photo-open").addEventListener("click", () => {
  if (document.getElementById("photo-form").hidden) openPhotos();
  else closePhotos();
});
document.getElementById("photo-close").addEventListener("click", closePhotos);
document.getElementById("photo-input").addEventListener("change", async (e) => {
  const file = e.target.files[0];
  e.target.value = ""; // so the same photo can be picked again
  const r = currentRecipe;
  if (!file || !r) return;
  photoMessage("photo-status", "Saving your photo…");
  try {
    setPhoto(r, await addPhoto(r.id, file));
    closePhotos();
    window.scrollTo({ top: 0, behavior: "smooth" });
  } catch (err) {
    photoMessage("photo-status", err.message, true);
  }
});

// The end of cooking is the best moment to take the photo.
// r is null when the recipe couldn't be loaded.
function showFinishedPhoto(r) {
  document.getElementById("finish-upload").hidden = !r;
  document.getElementById("finish-photo").replaceChildren(...(r && r.photo ? [photoImage(r.id, r.photo)] : []));
  document.getElementById("finish-photo-label").textContent = r && r.photo ? "Take a new photo" : "Take a photo of it";
  photoMessage("finish-photo-status", "");
}
document.getElementById("finish-photo-input").addEventListener("change", async (e) => {
  const file = e.target.files[0];
  e.target.value = "";
  const r = cookRecipe;
  if (!file || !r) return;
  photoMessage("finish-photo-status", "Saving your photo…");
  try {
    r.photo = await addPhoto(r.id, file);
    showFinishedPhoto(r);
  } catch (err) {
    photoMessage("finish-photo-status", err.message, true);
  }
});
