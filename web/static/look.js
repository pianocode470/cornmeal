// The app's look: each recipe's color, and its name in big lettering.
// Loaded before the other scripts, which use these.
"use strict";

// Each recipe keeps one of the six colors in app.css, so it looks the same
// on every screen.
const FIELDS = 6;

function fieldOf(recipeId) {
  return String(Number(recipeId) % FIELDS);
}

// setField colors the page behind the current screen, and the phone's own
// bar above it.
function setField(field) {
  document.body.dataset.field = field;
  const color = getComputedStyle(document.body).getPropertyValue("--field").trim();
  document.querySelector("meta[name=theme-color]").content = color;
}

// lineLength is the fewest letters a line needs so that the text fits on
// this many lines without cutting a word.
function lineLength(text, lines) {
  const words = text.split(/\s+/).filter(Boolean).map((w) => w.length);
  let width = Math.max(1, ...words);
  for (; ; width++) {
    let used = 1;
    let at = -1;
    for (const w of words) {
      if (at + 1 + w > width) { used++; at = w; } else at += 1 + w;
    }
    if (used <= lines) return width;
  }
}

// poster sets a name in the biggest lettering that fits its box; app.css
// turns the line length into a size.
function poster(node, text, lines = 3) {
  node.classList.add("poster");
  node.style.setProperty("--letters", lineLength(text, lines));
  return node;
}

// amountEnd is how much of an ingredient line is its amount, like the
// "1½ lb" of "1½ lb chicken", so it can be shown bold. The words are never changed.
function amountEnd(line) {
  const m = line.match(/^[\d¼½¾⅓⅔⅛⅜⅝⅞][\d¼½¾⅓⅔⅛⅜⅝⅞.,/\s–-]*(?:(?:cups?|tbsps?|tablespoons?|tsps?|teaspoons?|oz|ounces?|lbs?|pounds?|kg|g|grams?|ml|l|liters?|cans?|cloves?|pinch|quarts?|pints?)\b\.?)?/i);
  return m ? m[0].trimEnd().length : 0;
}

// sectionHead is a store section's heading, in that section's color.
const SECTION_FIELDS = { "Produce": 4, "Meat & fish": 0, "Dairy & eggs": 2, "Bakery": 5, "Pantry": 1, "Spices & herbs": 3, "Frozen": 2 };

function sectionHead(title, left) {
  const h = document.createElement("h2");
  h.className = "band";
  h.dataset.field = SECTION_FIELDS[title] ?? 5;
  h.append(title);
  if (left !== undefined) {
    const small = document.createElement("small");
    small.textContent = left ? `${left} left` : "All done";
    h.append(small);
  }
  return h;
}

// setMeter fills a bar to show how much of a list is done.
function setMeter(id, done, total) {
  document.getElementById(id).firstElementChild.style.width = `${total ? (done / total) * 100 : 0}%`;
}

// celebrate throws confetti around the last screen of cooking.
function celebrate(box) {
  box.replaceChildren();
  for (let i = 0; i < 28; i++) {
    const bit = document.createElement("span");
    const angle = (i / 28) * 2 * Math.PI;
    const far = 14 + Math.random() * 40;
    bit.style.left = `${50 + far * Math.cos(angle)}%`;
    bit.style.top = `${50 + far * Math.sin(angle)}%`;
    bit.style.rotate = `${Math.round(Math.random() * 180)}deg`;
    box.append(bit);
  }
}
