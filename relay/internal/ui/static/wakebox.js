(function () {
  // Reset the "Add a target" form on a successful submit. Lives here (not as
  // hx-on::after-request="...") because inline event handlers violate CSP.
  document.body.addEventListener("htmx:afterRequest", function (evt) {
    var elt = evt.detail.elt;
    if (!elt || !evt.detail.successful) return;

    if (elt.matches && elt.matches(".add-target form")) {
      elt.reset();
    }

    // Flash "Sent ✓" on a successful wake (Wake button has hx-swap="none" so
    // HTMX itself doesn't touch the DOM — the only feedback the user gets is
    // from this listener).
    if (elt.classList && elt.classList.contains("wake")) {
      var original = elt.textContent;
      elt.textContent = "Sent ✓";
      elt.disabled = true;
      setTimeout(function () {
        elt.textContent = original;
        elt.disabled = false;
      }, 1500);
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
