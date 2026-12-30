// Signing out this device: the button at the top and the one in Settings
// both ask first, so a stray tap never does it.
"use strict";

// signOut ends this device's session. It fails if the device is still signed
// in afterwards, so nothing on it is cleared too early.
async function signOut(call) {
  try {
    await call("POST", "/api/signout");
  } catch {
    let session = {};
    try { session = await call("GET", "/api/session"); } catch { /* no answer */ }
    if (session.signed_in !== false) throw new Error("Can't reach Cornmeal, so you're still signed in. Please try again.");
  }
}

function signOutText(hasStoreList) {
  return "You'll need the household password to get back in. Your recipes, plans and lists stay in Cornmeal."
    + (hasStoreList ? " The store list saved on this device will be cleared." : "");
}

function wireSignOut() {
  const ask = document.getElementById("signout-ask");
  const yes = document.getElementById("signout-yes");
  const error = document.getElementById("signout-error");
  for (const id of ["signout-top", "signout"]) {
    document.getElementById(id).addEventListener("click", () => {
      document.getElementById("signout-ask-text").textContent = signOutText(Boolean(storeList));
      error.hidden = true;
      ask.showModal();
    });
  }
  document.getElementById("signout-no").addEventListener("click", () => ask.close());
  yes.addEventListener("click", async () => {
    yes.disabled = true;
    error.hidden = true;
    try {
      await signOut(api);
      ask.close();
      finishStore(); // the list on this device goes too
      location.hash = "#/";
      await refreshSession();
    } catch (err) {
      error.textContent = err.message;
      error.hidden = false;
    } finally {
      yes.disabled = false;
    }
  });
}

if (typeof document !== "undefined") wireSignOut();
