(function () {
  // All interactivity lives in this external file: inline handlers
  // (hx-on / onclick) violate the strict CSP (script-src 'self').

  function flash(el, text, opts) {
    opts = opts || {};
    var cls = opts.cls || "is-ok";
    var ms = opts.ms || 1500;
    var original = el.getAttribute("data-label") || el.textContent;
    el.setAttribute("data-label", original);
    el.textContent = text;
    el.disabled = true;
    el.classList.add(cls);
    setTimeout(function () {
      el.textContent = original;
      el.disabled = false;
      el.classList.remove(cls);
    }, ms);
  }

  // Transient status toast for wake feedback. A single fixed-position element,
  // so the message never resizes the button/row that triggered it (unlike
  // flash(), which mutates the control's own text). role=status + aria-live
  // announce it to screen readers.
  var toastEl = null;
  var toastTimer = null;
  function toast(message, variant) {
    if (!toastEl) {
      toastEl = document.createElement("div");
      toastEl.setAttribute("role", "status");
      toastEl.setAttribute("aria-live", "polite");
      document.body.appendChild(toastEl);
    }
    toastEl.textContent = message;
    toastEl.className = "toast toast--" + (variant || "ok") + " show";
    if (toastTimer) {
      clearTimeout(toastTimer);
    }
    toastTimer = setTimeout(function () {
      toastEl.classList.remove("show");
    }, 3500);
  }

  // ---- Copy-to-clipboard (the wake URL). The value is carried in
  // data-copy so we never depend on DOM text layout. ----
  document.body.addEventListener("click", function (evt) {
    var copyBtn = evt.target.closest("[data-copy]");
    if (copyBtn) {
      var value = copyBtn.getAttribute("data-copy");
      if (navigator.clipboard && navigator.clipboard.writeText) {
        navigator.clipboard.writeText(value).then(
          function () { flash(copyBtn, "Copied ✓"); },
          function () { flash(copyBtn, "Press & hold the link"); }
        );
      } else {
        flash(copyBtn, "Press & hold the link");
      }
      return;
    }

    // ---- Stepper advance. The flow container carries data-active-step;
    // panels and step pips are tagged with data-step. Advancing reveals the
    // next panel and repaints the pips. ----
    var nextBtn = evt.target.closest("[data-step-next]");
    if (nextBtn) {
      var flow = nextBtn.closest("[data-active-step]");
      if (!flow) return;
      var current = parseInt(flow.getAttribute("data-active-step"), 10) || 1;
      var next = current + 1;
      flow.setAttribute("data-active-step", String(next));

      flow.querySelectorAll(".step-panel").forEach(function (panel) {
        panel.hidden = parseInt(panel.getAttribute("data-step"), 10) !== next;
      });
      flow.querySelectorAll("ol.stepper .step").forEach(function (pip) {
        var n = parseInt(pip.getAttribute("data-step"), 10);
        pip.classList.toggle("is-done", n < next);
        pip.classList.toggle("is-active", n === next);
      });
      flow.scrollIntoView({ behavior: "smooth", block: "start" });
    }
  });

  document.body.addEventListener("htmx:afterRequest", function (evt) {
    var elt = evt.detail.elt;
    if (!elt || !evt.detail.successful) return;

    // Reset the "Add a target" form after a successful submit.
    if (elt.matches && elt.matches(".add-target form")) {
      elt.reset();
    }

    // Wake buttons use hx-swap="none", so this toast is the only feedback. We
    // toast rather than relabel the button so the long offline message can't
    // resize the row. The relay distinguishes delivery: 200 means a connected
    // device picked the command up; 202 means it was queued but nothing was
    // listening (the box is likely offline). 4xx/5xx → htmx:responseError.
    // Neither the relay nor the board can see whether the PC actually woke, so
    // the success text claims delivery only.
    if (elt.classList && elt.classList.contains("wake")) {
      var status = evt.detail.xhr ? evt.detail.xhr.status : 0;
      if (status === 202) {
        toast("WakeBox didn’t respond — is it online?", "warn");
      } else {
        toast("Delivered to your WakeBox ✓", "ok");
      }
    }
  });

  // Outline the offending control on any 4xx/5xx so failures aren't silent.
  document.body.addEventListener("htmx:responseError", function (evt) {
    var elt = evt.detail.elt;
    if (!elt || !elt.classList) return;
    elt.classList.add("error");
    setTimeout(function () { elt.classList.remove("error"); }, 2000);
  });
})();
