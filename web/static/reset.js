// "Forgot the password?" on the sign-in page. A new password needs a
// one-time code that only someone at the computer or NAS itself can see; the
// server says which way of getting one fits this device.
"use strict";

// forgotView says which parts of the page fit this session.
function forgotView(session) {
  const way = session.password_reset;
  const known = ["here", "computer", "container", "terminal"].includes(way) ? way : "terminal";
  // On another device there is no code to type: it's all done on the computer.
  return { way: known, form: known !== "computer" };
}

function drawForgot(session) {
  const v = forgotView(session);
  for (const way of ["here", "computer", "container", "terminal"]) {
    document.getElementById(`forgot-${way}`).hidden = way !== v.way;
  }
  document.getElementById("forgot-form").hidden = !v.form;
}

function wireForgot() {
  const show = document.getElementById("forgot-show");
  const status = document.getElementById("forgot-status");
  const say = (text, isError) => {
    status.textContent = text;
    status.className = isError ? "error" : "hint";
    status.hidden = !text;
  };
  show.addEventListener("click", async () => {
    show.disabled = true;
    say("");
    try {
      await api("POST", "/api/password-reset/code");
      say("Look for a small Cornmeal window with the code. It works for 15 minutes.");
      document.getElementById("forgot-code").focus();
    } catch (err) {
      say(err.message, true);
    } finally {
      show.disabled = false;
    }
  });
  window.addEventListener("hashchange", () => say(""));
}

if (typeof document !== "undefined") wireForgot();
