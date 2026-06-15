// WakeBox landing — progressive enhancement only. The page is fully usable with
// this file blocked: the waitlist form does a normal POST, the reveal targets
// stay visible, the FAQ is native <details>. Everything here is a nicety.
//
// No third-party calls, no inline handlers — the strict CSP forbids both, and
// the privacy pitch demands it.

(() => {
  "use strict";

  const root = document.documentElement;
  // Signals to CSS that JS is on, which is what *enables* the hide-then-reveal.
  // Without it, [data-reveal] elements render normally.
  root.classList.add("js");

  const reduceMotion = window.matchMedia("(prefers-reduced-motion: reduce)").matches;

  // ── sticky nav: solid background once scrolled ──
  const nav = document.getElementById("nav");
  if (nav) {
    const onScroll = () => nav.classList.toggle("is-scrolled", window.scrollY > 8);
    onScroll();
    window.addEventListener("scroll", onScroll, { passive: true });
  }

  // ── reveal on scroll ──
  const revealables = document.querySelectorAll("[data-reveal]");
  if (reduceMotion || !("IntersectionObserver" in window)) {
    revealables.forEach((el) => el.classList.add("in"));
  } else {
    const io = new IntersectionObserver(
      (entries, obs) => {
        entries.forEach((entry) => {
          if (entry.isIntersecting) {
            entry.target.classList.add("in");
            obs.unobserve(entry.target);
          }
        });
      },
      { rootMargin: "0px 0px -10% 0px", threshold: 0.1 }
    );
    revealables.forEach((el) => io.observe(el));
  }

  // ── wake demo: play the log once when seen, replay on the button ──
  const log = document.querySelector("[data-wake-log]");
  if (log && !reduceMotion) {
    const play = () => {
      log.classList.remove("is-playing");
      void log.offsetWidth; // force reflow so the animation restarts
      log.classList.add("is-playing");
    };
    if ("IntersectionObserver" in window) {
      const once = new IntersectionObserver((entries, obs) => {
        entries.forEach((e) => {
          if (e.isIntersecting) { play(); obs.disconnect(); }
        });
      }, { threshold: 0.4 });
      once.observe(log);
    } else {
      play();
    }
    const replayBtn = document.querySelector("[data-replay]");
    if (replayBtn) replayBtn.addEventListener("click", play);
  }

  // ── copy-to-clipboard for the docker snippet ──
  document.querySelectorAll("[data-copy]").forEach((box) => {
    const btn = box.querySelector("[data-copy-btn]");
    const code = box.querySelector("code");
    if (!btn || !code || !navigator.clipboard) return;
    btn.addEventListener("click", async () => {
      try {
        await navigator.clipboard.writeText(code.textContent.trim());
        const prev = btn.textContent;
        btn.textContent = "copied";
        btn.classList.add("is-copied");
        setTimeout(() => { btn.textContent = prev; btn.classList.remove("is-copied"); }, 1600);
      } catch { /* clipboard denied — leave the command for manual copy */ }
    });
  });

  // ── waitlist: submit via fetch, stay on the page, show inline status ──
  document.querySelectorAll("[data-signup]").forEach((form) => {
    const msg = form.querySelector("[data-signup-msg]");
    const submit = form.querySelector('button[type="submit"]');
    form.addEventListener("submit", async (e) => {
      e.preventDefault();
      if (msg) { msg.textContent = ""; msg.className = "signup__msg"; }
      if (submit) submit.disabled = true;

      try {
        const res = await fetch(form.action, {
          method: "POST",
          headers: { Accept: "application/json", "X-Requested-With": "fetch" },
          body: new FormData(form),
        });
        let ok = res.ok;
        let text = ok ? "You're on the list. We'll email you once, when it launches." : "Something went wrong. Try again.";
        try {
          const data = await res.json();
          if (typeof data.ok === "boolean") ok = data.ok;
          if (data.message) text = data.message;
        } catch { /* non-JSON response — fall back to the status text above */ }

        if (msg) {
          msg.textContent = text;
          msg.classList.add(ok ? "is-ok" : "is-err");
        }
        if (ok) form.querySelector('input[type="email"]').value = "";
      } catch {
        if (msg) { msg.textContent = "Network hiccup — please retry."; msg.classList.add("is-err"); }
      } finally {
        if (submit) submit.disabled = false;
      }
    });
  });
})();
