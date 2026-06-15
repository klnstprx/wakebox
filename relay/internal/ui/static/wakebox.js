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

    // Wake buttons use hx-swap="none", so this flash is the only feedback.
    // The relay distinguishes delivery: 200 means a connected device picked
    // the command up; 202 means it was queued but nothing was listening (the
    // box is likely offline). 4xx/5xx fall through to htmx:responseError.
    if (elt.classList && elt.classList.contains("wake")) {
      var status = evt.detail.xhr ? evt.detail.xhr.status : 0;
      if (status === 202) {
        flash(elt, "WakeBox didn’t respond — is it online?", { cls: "is-warn", ms: 4000 });
      } else {
        flash(elt, "Sent ✓");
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
