(() => {
  "use strict";

  const root = document.querySelector("[data-setup-app]");
  if (!root) return;

  const serialResult = root.querySelector("[data-serial-result]");
  const enrollmentResult = root.querySelector("[data-enrollment-result]");
  const storageKey = "wakebox.enrollment.v1";
  let setupDetails = null;
  let pollTimer = null;
  let creating = false;
  let readingSetup = false;

  function setResult(node, message, kind = "info") {
    node.replaceChildren();
    const p = document.createElement("p");
    p.className = `setup-message setup-message--${kind}`;
    p.textContent = message;
    node.append(p);
  }

  function randomSecret() {
    const bytes = new Uint8Array(32);
    crypto.getRandomValues(bytes);
    let binary = "";
    bytes.forEach((b) => { binary += String.fromCharCode(b); });
    return btoa(binary).replaceAll("+", "-").replaceAll("/", "_").replaceAll("=", "");
  }

  function encodeSetupCode(state) {
    const payload = JSON.stringify({
      version: 1,
      enrollment_id: state.id,
      setup_secret: state.setupSecret,
      relay_origin: location.origin,
      purpose: state.purpose,
    });
    return `WB1.${btoa(payload).replaceAll("+", "-").replaceAll("/", "_").replaceAll("=", "")}`;
  }

  function saveState(state) {
    sessionStorage.setItem(storageKey, JSON.stringify(state));
  }

  function loadState() {
    try { return JSON.parse(sessionStorage.getItem(storageKey)); } catch (_) { return null; }
  }

  function addCopyRow(label, value) {
    const wrap = document.createElement("div");
    wrap.className = "setup-copy";
    const title = document.createElement("strong");
    title.textContent = label;
    const code = document.createElement("code");
    code.textContent = value;
    const button = document.createElement("button");
    button.type = "button";
    button.className = "btn btn-ghost";
    button.textContent = "Copy";
    button.addEventListener("click", async () => {
      await navigator.clipboard.writeText(value);
      button.textContent = "Copied";
    });
    wrap.append(title, code, button);
    enrollmentResult.append(wrap);
  }

  function showPending(state) {
    enrollmentResult.replaceChildren();
    const p = document.createElement("p");
    p.className = "setup-message";
    p.textContent = state.purpose === "recover" ? "Recovery is waiting for the board." : "Registration is waiting for the board. Copy the full setup code below, starting with WB1., into the board's portal. The invite code is only used on this page.";
    enrollmentResult.append(p);
    addCopyRow("Setup code", encodeSetupCode(state));
    const note = document.createElement("p");
    note.className = "setup-note";
    note.textContent = `Expires ${new Date(state.expiresAt).toLocaleString()}. This tab will detect completion after you reconnect to your normal network.`;
    enrollmentResult.append(note);
  }

  function showComplete(state, deviceID) {
    if (pollTimer) clearTimeout(pollTimer);
    state.deviceID = deviceID;
    state.status = "completed";
    saveState(state);
    enrollmentResult.replaceChildren();
    const p = document.createElement("p");
    p.className = "setup-message setup-message--success";
    p.textContent = state.purpose === "recover" ? "Access recovered. Every previous dashboard link is revoked." : "Board registered and online.";
    enrollmentResult.append(p);
    addCopyRow("Private dashboard", `${location.origin}/d/${state.ownerSecret}`);
  }

  async function pollEnrollment(state) {
    if (!state || state.status === "completed") return;
    try {
      const response = await fetch(`/v1/enrollments/${encodeURIComponent(state.id)}`, {
        headers: { Authorization: `Bearer ${state.ownerSecret}` },
        cache: "no-store",
      });
      if (response.ok) {
        const result = await response.json();
        if (result.status === "completed") { showComplete(state, result.device_id); return; }
      } else if (response.status === 410) {
        setResult(enrollmentResult, "This setup code expired. Create a new one and submit it through the board portal.", "error");
        return;
      }
    } catch (_) {
      // Network switching is expected while the computer joins the board AP.
    }
    pollTimer = setTimeout(() => pollEnrollment(state), 3000);
  }

  async function createEnrollment(purpose) {
    if (creating) return;
    if (location.protocol !== "https:") {
      setResult(enrollmentResult, "Board enrollment requires an HTTPS relay.", "error");
      return;
    }
    if (purpose === "recover" && (!setupDetails || !setupDetails.device_id)) {
      setResult(enrollmentResult, "Read setup details from the board before starting recovery.", "error");
      return;
    }
    const inviteCode = purpose === "register" ? root.querySelector("[data-invite-code]").value.trim() : "";
    if (purpose === "register" && !inviteCode) {
      setResult(enrollmentResult, "Enter your invite code. If you don't have one, request access from the homepage.", "error");
      return;
    }
    const saved = loadState();
    if (saved && saved.id && saved.status === "pending" && Date.now() < Date.parse(saved.expiresAt)) {
      setResult(enrollmentResult, "A setup code is already pending in this tab. Reload to see it, or wait until it expires before creating another.", "error");
      return;
    }
    const state = saved && saved.status === "creating" && saved.purpose === purpose && saved.inviteCode === inviteCode
      ? saved : { purpose, ownerSecret: randomSecret(), setupSecret: randomSecret(), inviteCode, status: "creating" };
    setResult(enrollmentResult, "Creating a private setup code…");
    creating = true;
    try {
      // Persist before sending: a lost response must retry the same reservation.
      saveState(state);
      const response = await fetch("/v1/enrollments", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ purpose, owner_secret: state.ownerSecret, setup_secret: state.setupSecret, invite_code: inviteCode }),
      });
      if (!response.ok) {
        if (response.status === 403) throw new Error("This invite is invalid, expired, revoked, or already in use.");
        throw new Error(await response.text() || `HTTP ${response.status}`);
      }
      const result = await response.json();
      state.id = result.id;
      state.status = "pending";
      state.expiresAt = result.expires_at;
      state.deviceID = setupDetails && setupDetails.device_id;
      saveState(state);
      showPending(state);
      pollEnrollment(state);
    } catch (error) {
      setResult(enrollmentResult, `Could not create enrollment: ${error.message}. Retry when connected to the internet.`, "error");
    } finally {
      creating = false;
    }
  }

  async function readSetupDetails() {
    if (readingSetup) return;
    if (!("serial" in navigator)) {
      setResult(serialResult, "Web Serial is unavailable. Use desktop Chrome or Edge over HTTPS.", "error");
      return;
    }
    setResult(serialResult, "Choose the ESP32 serial port…");
    readingSetup = true;
    const readButton = root.querySelector("[data-read-setup]");
    readButton.disabled = true;
    let port;
    let reader;
    let writer;
    try {
      port = await navigator.serial.requestPort();
      await port.open({ baudRate: 115200 });
      // Boot the application after flashing or a USB reconnect. Firmware keeps
      // an active setup request across this reset (including fresh enrollment).
      try {
        await port.setSignals({ dataTerminalReady: false, requestToSend: true });
        await new Promise(resolve => setTimeout(resolve, 100));
      } catch (_) {
        // Bridges without signal control can still answer command retries.
      } finally {
        try {
          await port.setSignals({ dataTerminalReady: false, requestToSend: false });
        } catch (_) {}
      }
      reader = port.readable.getReader();
      writer = port.writable.getWriter();
      const deadline = Date.now() + 15000;
      const bootGraceUntil = Date.now() + 3000;
      const decoder = new TextDecoder();
      const command = new TextEncoder().encode("WB_SETUP_INFO\n");
      let pendingRead = reader.read();
      let nextCommand = Date.now() + 750;
      let input = "";
      while (Date.now() < deadline) {
        if (Date.now() >= nextCommand) {
          await writer.write(command);
          nextCommand = Date.now() + 750;
        }
        let timer;
        let result;
        try {
          result = await Promise.race([pendingRead, new Promise(resolve => {
            timer = setTimeout(() => resolve(null), Math.max(1, Math.min(nextCommand, deadline) - Date.now()));
          })]);
        } finally { clearTimeout(timer); }
        if (!result) continue;
        const { value, done } = result;
        if (done) throw new Error("board disconnected");
        input += decoder.decode(value, { stream: true });
        for (const line of input.split(/\r?\n/)) {
          if (!line.trim().startsWith("{")) continue;
          let details;
          try { details = JSON.parse(line.trim()); } catch (_) { continue; }
          if (details.version !== 1 || !details.firmware_version || !details.setup_state) continue;
          if (details.setup_state !== "active" && Date.now() < bootGraceUntil) continue;
          setupDetails = details;
          serialResult.replaceChildren();
          const message = document.createElement("p");
          message.className = "setup-message setup-message--success";
          message.textContent = `Firmware ${details.firmware_version}; state: ${details.setup_state}.`;
          if (details.setup_state !== "active") message.textContent += " Hold BOOT for ten seconds, release it, then read setup details again.";
          serialResult.append(message);
          if (details.hotspot_ssid && details.hotspot_password) {
            const values = [["Setup network", details.hotspot_ssid], ["Password", details.hotspot_password], ["Portal", details.portal_address]];
            for (const [label, value] of values) {
              const row = document.createElement("p");
              const strong = document.createElement("strong"); strong.textContent = `${label}: `;
              const code = document.createElement("code"); code.textContent = value;
              row.append(strong, code); serialResult.append(row);
            }
          }
          return;
        }
        input = input.slice(input.lastIndexOf("\n") + 1).slice(-8192);
        pendingRead = reader.read();
      }
      throw new Error("timed out waiting for WB_SETUP_INFO");
    } catch (error) {
      const message = error.name === "NotFoundError" ? "Port permission was denied. Select Read setup details to try again." :
        error.name === "InvalidStateError" ? "That serial port is busy. Close the installer or serial monitor, then retry." :
        `Could not read setup details: ${error.message}. Hold BOOT for ten seconds and release it, close any other USB connections, then retry.`;
      setResult(serialResult, message, "error");
    } finally {
      if (reader) { try { await reader.cancel(); } catch (_) {} reader.releaseLock(); }
      if (writer) writer.releaseLock();
      if (port) { try { await port.close(); } catch (_) {} }
      readingSetup = false;
      readButton.disabled = false;
    }
  }

  root.querySelector("[data-read-setup]").addEventListener("click", readSetupDetails);
  root.querySelector("[data-show-recovery]").addEventListener("click", () => { root.querySelector("[data-recovery-confirm]").hidden = false; });
  root.querySelector("[data-revoke-confirm]").addEventListener("change", (event) => { root.querySelector('[data-enroll="recover"]').disabled = !event.target.checked; });
  root.querySelectorAll("[data-enroll]").forEach((button) => button.addEventListener("click", () => createEnrollment(button.dataset.enroll)));

  const saved = loadState();
  if (saved) {
    if (saved.inviteCode) root.querySelector("[data-invite-code]").value = saved.inviteCode;
    if (saved.status === "completed" && saved.deviceID) showComplete(saved, saved.deviceID);
    else if (saved.id) { showPending(saved); pollEnrollment(saved); }
    else { setResult(enrollmentResult, "Registration was interrupted. Retry to continue with the same invite."); }
  }
})();
