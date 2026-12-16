(() => {
  "use strict";

  const root = document.querySelector("[data-setup-app]");
  if (!root) return;

  const storageKey = "wakebox.enrollment.v1";
  const flashStatus = root.querySelector("[data-flash-status]");
  const pairStatus = root.querySelector("[data-pair-status]");
  const wifiPlaceholder = root.querySelector("[data-wifi-placeholder]");
  const wifiHandoff = root.querySelector("[data-wifi-handoff]");
  const enrollmentResult = root.querySelector("[data-enrollment-result]");
  const updateStatus = root.querySelector("[data-update-status]");
  const wifiOnlyResult = root.querySelector("[data-wifi-only-result]");
  const recoverResult = root.querySelector("[data-recover-result]");

  const flashStep = root.querySelector('[data-step="flash"]');
  const pairStep = root.querySelector('[data-step="pair"]');
  const wifiStep = root.querySelector('[data-step="wifi"]');
  const inviteInput = root.querySelector("[data-invite-code]");
  const pairButton = root.querySelector("[data-pair-board]");
  const skipFlashButton = root.querySelector("[data-skip-flash]");
  const showWifiButton = root.querySelector("[data-show-wifi]");
  const recoverButton = root.querySelector('[data-enroll="recover"]');
  const revokeConfirm = root.querySelector("[data-revoke-confirm]");

  let activeMode = "new";
  let lastInstallerMode = "new";
  let lastPort = null;
  let pollTimer = null;
  let serialBusy = false;

  function setMode(mode) {
    activeMode = mode;
    root.querySelectorAll("[data-mode-tab]").forEach((tab) => {
      const selected = tab.dataset.modeTab === mode;
      tab.setAttribute("aria-selected", selected ? "true" : "false");
    });
    root.querySelectorAll("[data-mode-panel]").forEach((panel) => {
      panel.hidden = panel.dataset.modePanel !== mode;
    });
  }

  function setResult(node, message, kind = "info") {
    node.replaceChildren();
    if (!message) return;
    const p = document.createElement("p");
    p.className = kind === "info" ? "setup-message" : `setup-message setup-message--${kind}`;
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

  function makeCopyRow(label, value) {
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
      setTimeout(() => { button.textContent = "Copy"; }, 2000);
    });
    wrap.append(title, code, button);
    return wrap;
  }

  function makeHotspotChecklist(details, options = {}) {
    const container = document.createElement("div");
    container.className = "setup-checklist";

    const intro = document.createElement("p");
    intro.className = "setup-message setup-message--success";
    intro.textContent = options.header || "Board ready for Wi-Fi setup.";
    container.append(intro);

    const list = document.createElement("ol");
    const step1 = document.createElement("li");
    step1.textContent = "Join the board's temporary Wi-Fi network from your computer or phone:";
    list.append(step1);
    container.append(list);

    if (details.hotspotSsid) container.append(makeCopyRow("Wi-Fi network", details.hotspotSsid));
    if (details.hotspotPassword) container.append(makeCopyRow("Wi-Fi password", details.hotspotPassword));

    const list2 = document.createElement("ol");
    list2.start = 2;
    const step2 = document.createElement("li");
    const portalUrl = details.portalAddress || "http://192.168.4.1/";
    step2.innerHTML = "";
    step2.append("Open ");
    const strong = document.createElement("strong");
    strong.textContent = portalUrl;
    step2.append(strong);
    step2.append(options.step2Text || ", choose your home 2.4 GHz Wi-Fi, enter its password, and save.");
    list2.append(step2);

    if (options.manualCode) {
      const codeStep = document.createElement("li");
      codeStep.textContent = "This board uses older firmware, so paste this pairing code in the board portal too:";
      list2.append(codeStep);
    }

    const step3 = document.createElement("li");
    step3.textContent = options.step3Text || "Switch back to your normal Wi-Fi network.";
    list2.append(step3);
    container.append(list2);

    if (options.manualCode) {
      container.append(makeCopyRow("Pairing code", options.manualCode));
    }

    return container;
  }

  function showWaitingBanner(targetNode, state, message) {
    targetNode.replaceChildren();
    const box = document.createElement("div");
    box.className = "callout callout--warn setup-waiting";
    const p = document.createElement("p");
    p.textContent = message;
    const note = document.createElement("p");
    note.className = "setup-note";
    note.textContent = `Expires ${new Date(state.expiresAt).toLocaleString()}. Keep this tab open until your private dashboard link appears.`;
    box.append(p, note);
    targetNode.append(box);
  }

  function showPending(state) {
    if (state.purpose === "recover") {
      setMode("recover");
      if (state.autoRestarting) {
        showWaitingBanner(
          recoverResult,
          state,
          "Recovery code sent over USB. The board is restarting onto your saved Wi-Fi and will finish recovery automatically."
        );
      } else {
        const resultWrap = document.createElement("div");
        const manualCode = state.usbPushed ? "" : encodeSetupCode(state);
        if (state.hotspotSsid) {
          resultWrap.append(makeHotspotChecklist(state, {
            header: "Recovery prepared.",
            step2Text: state.usbPushed
              ? ", confirm recovery (or choose Change Wi-Fi if needed), and save."
              : ", paste the recovery code below under Recover access, and submit.",
            manualCode,
          }));
        } else if (manualCode) {
          resultWrap.append(makeCopyRow("Recovery code", manualCode));
        }
        const waitBox = document.createElement("div");
        showWaitingBanner(waitBox, state, "Waiting for the board to finish recovery.");
        resultWrap.append(waitBox);
        recoverResult.replaceChildren(resultWrap);
      }
      return;
    }

    setMode("new");
    flashStep.classList.add("setup-stage--done");
    pairStep.classList.remove("setup-stage--muted");
    pairStep.classList.add("setup-stage--done");
    wifiStep.classList.remove("setup-stage--muted");
    wifiPlaceholder.hidden = true;

    const manualCode = state.usbPushed ? "" : encodeSetupCode(state);
    if (state.hotspotSsid) {
      wifiHandoff.replaceChildren(makeHotspotChecklist(state, {
        header: state.usbPushed
          ? "Pairing code saved to the board over USB."
          : "Relay pairing created.",
        step2Text: state.usbPushed
          ? ", pick your home 2.4 GHz Wi-Fi, enter its password, and click Connect and finish. No pairing code is needed."
          : ", pick your home 2.4 GHz Wi-Fi, enter its password, and paste the pairing code below.",
        manualCode,
      }));
    } else {
      wifiHandoff.replaceChildren();
      if (manualCode) wifiHandoff.append(makeCopyRow("Pairing code", manualCode));
    }

    showWaitingBanner(
      enrollmentResult,
      state,
      "Waiting for your board to connect to the relay after you save home Wi-Fi."
    );
  }

  function showComplete(state, deviceID) {
    if (pollTimer) clearTimeout(pollTimer);
    state.deviceID = deviceID;
    state.status = "completed";
    saveState(state);

    const url = `${location.origin}/d/${state.ownerSecret}`;
    const targetNode = state.purpose === "recover" ? recoverResult : enrollmentResult;

    if (state.purpose === "recover") {
      setMode("recover");
    } else {
      setMode("new");
      flashStep.classList.add("setup-stage--done");
      pairStep.classList.add("setup-stage--done");
      wifiStep.classList.remove("setup-stage--muted");
      wifiStep.classList.add("setup-stage--done");
      wifiPlaceholder.hidden = true;
      wifiHandoff.replaceChildren();
    }

    targetNode.replaceChildren();
    const p = document.createElement("p");
    p.className = "setup-message setup-message--success";
    p.textContent = state.purpose === "recover"
      ? "Access recovered. Every previous dashboard link is revoked. Save this replacement link."
      : "Board registered and online. Save this private dashboard link now.";
    targetNode.append(p);
    targetNode.append(makeCopyRow("Private dashboard", url));

    const actions = document.createElement("div");
    actions.className = "setup-actions";
    const openLink = document.createElement("a");
    openLink.href = url;
    openLink.target = "_blank";
    openLink.rel = "noopener";
    openLink.className = "btn btn-primary";
    openLink.textContent = "Open dashboard";
    actions.append(openLink);

    const resetBtn = document.createElement("button");
    resetBtn.type = "button";
    resetBtn.className = "btn btn-ghost";
    resetBtn.textContent = "Set up another board";
    resetBtn.addEventListener("click", () => {
      sessionStorage.removeItem(storageKey);
      location.reload();
    });
    actions.append(resetBtn);
    targetNode.append(actions);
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
        if (result.status === "completed") {
          showComplete(state, result.device_id);
          return;
        }
      } else if (response.status === 410) {
        const targetNode = state.purpose === "recover" ? recoverResult : enrollmentResult;
        setResult(targetNode, "This setup code expired. Start the pairing step again.", "error");
        return;
      }
    } catch (_) {
      // Network switching is expected while the computer joins the board AP.
    }
    pollTimer = setTimeout(() => pollEnrollment(state), 3000);
  }

  async function waitForPortClose(port, timeoutMs = 1200) {
    const deadline = Date.now() + timeoutMs;
    while ((port.readable || port.writable) && Date.now() < deadline) {
      await new Promise((resolve) => setTimeout(resolve, 60));
    }
  }

  async function openBoardPort() {
    if (lastPort) {
      await waitForPortClose(lastPort);
      try {
        await lastPort.open({ baudRate: 115200 });
        return lastPort;
      } catch (err) {
        if (err && err.name === "InvalidStateError") throw err;
      }
    }
    if (typeof navigator.serial.getPorts === "function") {
      const granted = await navigator.serial.getPorts();
      if (granted.length === 1) {
        try {
          await waitForPortClose(granted[0], 600);
          await granted[0].open({ baudRate: 115200 });
          lastPort = granted[0];
          return granted[0];
        } catch (err) {
          if (err && err.name === "InvalidStateError") throw err;
        }
      }
    }
    const port = await navigator.serial.requestPort();
    await port.open({ baudRate: 115200 });
    lastPort = port;
    return port;
  }

  async function withBoardSerial(work) {
    if (!("serial" in navigator)) {
      throw new Error("Web Serial is unavailable. Use a desktop browser with Web Serial over HTTPS.");
    }
    const port = await openBoardPort();
    let reader;
    let writer;
    try {
      const info = typeof port.getInfo === "function" ? port.getInfo() : null;
      const isEspressifNativeUsb = info && info.usbVendorId === 0x303a;
      if (!isEspressifNativeUsb) {
        // Boot the application after flashing or a USB reconnect on UART bridges.
        // Native Espressif USB-CDC drops its port on reset, so skip the pulse there.
        try {
          await port.setSignals({ dataTerminalReady: false, requestToSend: true });
          await new Promise((resolve) => setTimeout(resolve, 100));
        } catch (_) {
          // Bridges without signal control can still answer command retries.
        } finally {
          try {
            await port.setSignals({ dataTerminalReady: false, requestToSend: false });
          } catch (_) {}
        }
      }

      reader = port.readable.getReader();
      writer = port.writable.getWriter();
      const decoder = new TextDecoder();
      const encoder = new TextEncoder();
      let pendingRead = reader.read();
      let buffer = "";
      const queuedLines = [];

      async function nextJsonObject(timeoutMs, repeatCommand, repeatEveryMs) {
        const deadline = Date.now() + timeoutMs;
        let nextSend = repeatCommand ? Date.now() + 750 : deadline + 1;
        while (Date.now() < deadline) {
          while (queuedLines.length > 0) {
            const line = queuedLines.shift().trim();
            if (!line.startsWith("{")) continue;
            try {
              const obj = JSON.parse(line);
              if (obj && obj.version === 1) return obj;
            } catch (_) {}
          }
          if (repeatCommand && Date.now() >= nextSend) {
            await writer.write(encoder.encode(repeatCommand));
            nextSend = Date.now() + repeatEveryMs;
          }
          const waitUntil = Math.min(deadline, nextSend);
          let timer;
          let result;
          try {
            result = await Promise.race([
              pendingRead,
              new Promise((resolve) => {
                timer = setTimeout(() => resolve(null), Math.max(1, waitUntil - Date.now()));
              }),
            ]);
          } finally {
            clearTimeout(timer);
          }
          if (!result) continue;
          const { value, done } = result;
          if (done) throw new Error("board disconnected");
          buffer += decoder.decode(value, { stream: true });
          const parts = buffer.split(/\r?\n/);
          buffer = parts.pop() || "";
          if (buffer.length > 8192) buffer = buffer.slice(-8192);
          for (const part of parts) queuedLines.push(part);
          pendingRead = reader.read();
        }
        return null;
      }

      async function readSetupInfo() {
        const deadline = Date.now() + 15000;
        const bootGraceUntil = Date.now() + 3000;
        while (Date.now() < deadline) {
          const obj = await nextJsonObject(deadline - Date.now(), "WB_SETUP_INFO\n", 750);
          if (!obj) break;
          if (!obj.firmware_version || !obj.setup_state) continue;
          if (obj.setup_state !== "active" && Date.now() < bootGraceUntil) continue;
          return obj;
        }
        throw new Error("timed out waiting for WB_SETUP_INFO");
      }

      async function sendSetupCode(setupCode) {
        await writer.write(encoder.encode(`WB_SETUP_CODE ${setupCode}\n`));
        const deadline = Date.now() + 4000;
        while (Date.now() < deadline) {
          const obj = await nextJsonObject(deadline - Date.now(), null, 0);
          if (!obj) break;
          if (obj.cmd !== "setup_code") continue;
          return {
            supported: true,
            ok: !!obj.ok,
            error: obj.error || "",
            purpose: obj.purpose || "",
            deviceId: obj.device_id || "",
            enrollmentId: obj.enrollment_id || "",
            autoRestarting: !!obj.auto_restarting,
          };
        }
        return { supported: false };
      }

      return await work({ readSetupInfo, sendSetupCode });
    } finally {
      if (reader) {
        try { await reader.cancel(); } catch (_) {}
        reader.releaseLock();
      }
      if (writer) writer.releaseLock();
      try { await port.close(); } catch (_) {}
    }
  }

  function formatSerialError(error, retryLabel) {
    if (error && error.name === "NotFoundError") {
      return `No USB port was selected. Click ${retryLabel} to try again.`;
    }
    if (error && error.name === "InvalidStateError") {
      return "That serial port is busy. Close any serial monitor or installer dialog, then retry.";
    }
    return `Could not talk to the board over USB: ${error.message}. Make sure the board is plugged in, hold BOOT for 10 seconds and release if needed, then retry.`;
  }

  async function reserveEnrollment(purpose, inviteCode, statusNode) {
    const saved = loadState();
    if (saved && saved.id && saved.status === "pending" && Date.now() < Date.parse(saved.expiresAt)) {
      if (saved.purpose === purpose) return saved;
      throw new Error("Another setup is still pending in this tab. Wait for it to finish or expire before starting a different one.");
    }
    const state = saved && saved.status === "creating" && saved.purpose === purpose && saved.inviteCode === inviteCode
      ? saved
      : { purpose, ownerSecret: randomSecret(), setupSecret: randomSecret(), inviteCode, status: "creating" };

    setResult(statusNode, "Reserving pairing with the relay…");
    saveState(state);
    const response = await fetch("/v1/enrollments", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        purpose,
        owner_secret: state.ownerSecret,
        setup_secret: state.setupSecret,
        invite_code: inviteCode,
      }),
    });
    if (!response.ok) {
      if (response.status === 403) throw new Error("This invite is invalid, expired, revoked, or already in use.");
      throw new Error(await response.text() || `HTTP ${response.status}`);
    }
    const result = await response.json();
    state.id = result.id;
    state.status = "pending";
    state.expiresAt = result.expires_at;
    saveState(state);
    return state;
  }

  async function handlePairBoard() {
    if (serialBusy) return;
    if (location.protocol !== "https:") {
      setResult(pairStatus, "Board enrollment requires an HTTPS relay.", "error");
      return;
    }
    const saved = loadState();
    if (saved && saved.id && saved.status === "pending" && Date.now() < Date.parse(saved.expiresAt)) {
      showPending(saved);
      pollEnrollment(saved);
      return;
    }
    const inviteCode = inviteInput.value.trim();
    if (!inviteCode) {
      setResult(pairStatus, "Enter your invite code. If you do not have one, request access from the homepage.", "error");
      inviteInput.focus();
      return;
    }

    serialBusy = true;
    pairButton.disabled = true;
    setResult(pairStatus, "Connecting to the board over USB…");
    try {
      const outcome = await withBoardSerial(async ({ readSetupInfo, sendSetupCode }) => {
        const details = await readSetupInfo();
        if (details.setup_state !== "active") {
          throw new Error("The board is not in setup mode. Hold BOOT for 10 seconds, release it, and retry.");
        }
        if (details.enrolled) {
          throw new Error("This board is already registered. Open the Recover / Wi-Fi tab instead, or re-flash with Erase device checked.");
        }
        const state = await reserveEnrollment("register", inviteCode, pairStatus);
        state.hotspotSsid = details.hotspot_ssid || "";
        state.hotspotPassword = details.hotspot_password || "";
        state.portalAddress = details.portal_address || "http://192.168.4.1/";
        state.deviceID = details.device_id || "";

        setResult(pairStatus, "Sending pairing code to the board over USB…");
        const push = await sendSetupCode(encodeSetupCode(state));
        if (push.supported && !push.ok) {
          throw new Error(push.error || "The board rejected the pairing code.");
        }
        state.usbPushed = !!(push.supported && push.ok);
        if (push.deviceId) state.deviceID = push.deviceId;
        saveState(state);
        return state;
      });
      setResult(pairStatus, "");
      showPending(outcome);
      pollEnrollment(outcome);
    } catch (error) {
      const msg = error.name === "NotFoundError" || error.name === "InvalidStateError" || /timed out|board disconnected|Web Serial/.test(error.message)
        ? formatSerialError(error, "Pair this board")
        : error.message;
      setResult(pairStatus, msg, "error");
    } finally {
      serialBusy = false;
      pairButton.disabled = false;
    }
  }

  async function handleShowWifi() {
    if (serialBusy) return;
    serialBusy = true;
    showWifiButton.disabled = true;
    setResult(wifiOnlyResult, "Reading board Wi-Fi details over USB…");
    try {
      const details = await withBoardSerial(async ({ readSetupInfo }) => readSetupInfo());
      if (details.setup_state !== "active") {
        setResult(
          wifiOnlyResult,
          `Firmware ${details.firmware_version}; state: ${details.setup_state}. Hold BOOT for 10 seconds, release it, then click Show board Wi-Fi details again.`,
          "error"
        );
        return;
      }
      wifiOnlyResult.replaceChildren(makeHotspotChecklist({
        hotspotSsid: details.hotspot_ssid,
        hotspotPassword: details.hotspot_password,
        portalAddress: details.portal_address || "http://192.168.4.1/",
      }, {
        header: `Firmware ${details.firmware_version} is ready for a Wi-Fi change.`,
        step2Text: ", choose Change Wi-Fi, pick your 2.4 GHz network, and save.",
        step3Text: "Reconnect to your normal network and open your existing dashboard link.",
      }));
    } catch (error) {
      setResult(wifiOnlyResult, formatSerialError(error, "Show board Wi-Fi details"), "error");
    } finally {
      serialBusy = false;
      showWifiButton.disabled = false;
    }
  }

  async function handleRecoverAccess() {
    if (serialBusy) return;
    if (location.protocol !== "https:") {
      setResult(recoverResult, "Recovery requires an HTTPS relay.", "error");
      return;
    }
    serialBusy = true;
    recoverButton.disabled = true;
    setResult(recoverResult, "Connecting to the board over USB…");
    try {
      const outcome = await withBoardSerial(async ({ readSetupInfo, sendSetupCode }) => {
        const details = await readSetupInfo();
        if (details.setup_state !== "active") {
          throw new Error("The board is not in setup mode. Hold BOOT for 10 seconds, release it, and retry.");
        }
        if (!details.device_id) {
          throw new Error("This board has no registration ID. Use New board setup instead.");
        }
        const state = await reserveEnrollment("recover", "", recoverResult);
        state.hotspotSsid = details.hotspot_ssid || "";
        state.hotspotPassword = details.hotspot_password || "";
        state.portalAddress = details.portal_address || "http://192.168.4.1/";
        state.deviceID = details.device_id;

        setResult(recoverResult, "Sending recovery code over USB…");
        const push = await sendSetupCode(encodeSetupCode(state));
        if (push.supported && !push.ok) {
          throw new Error(push.error || "The board rejected the recovery code.");
        }
        state.usbPushed = !!(push.supported && push.ok);
        state.autoRestarting = !!(push.supported && push.ok && push.autoRestarting);
        saveState(state);
        return state;
      });
      showPending(outcome);
      pollEnrollment(outcome);
    } catch (error) {
      const msg = error.name === "NotFoundError" || error.name === "InvalidStateError" || /timed out|board disconnected|Web Serial/.test(error.message)
        ? formatSerialError(error, "Recover access")
        : error.message;
      setResult(recoverResult, msg, "error");
    } finally {
      serialBusy = false;
      recoverButton.disabled = !revokeConfirm.checked;
    }
  }

  function attachInstallDialogWatcher(dialog) {
    if (dialog.port) lastPort = dialog.port;
    const installerMode = lastInstallerMode;
    let installFinished = false;
    let closing = false;

    function syncDialogState() {
      if (dialog._installState && dialog._installState.state === "finished") {
        installFinished = true;
      }
      if (!installFinished) return;
      if (dialog._state === "INSTALL" && dialog.shadowRoot) {
        const actions = dialog.shadowRoot.querySelector('[slot="actions"] ew-text-button');
        if (actions && actions.textContent.trim() === "Next") {
          actions.textContent = "Done";
        }
      }
      if (dialog._state === "DASHBOARD" && !closing) {
        closing = true;
        if (typeof dialog._closeDialog === "function") {
          dialog._closeDialog();
        } else {
          const ewDialog = dialog.shadowRoot && dialog.shadowRoot.querySelector("ew-dialog");
          if (ewDialog && typeof ewDialog.close === "function") ewDialog.close();
        }
      }
    }

    const attrObserver = new MutationObserver(syncDialogState);
    attrObserver.observe(dialog, { attributes: true, attributeFilter: ["state"] });
    const shadowObserver = new MutationObserver(syncDialogState);
    if (dialog.shadowRoot) {
      shadowObserver.observe(dialog.shadowRoot, { childList: true, subtree: true });
    }

    dialog.addEventListener("closed", () => {
      attrObserver.disconnect();
      shadowObserver.disconnect();
      if (!installFinished) return;
      setTimeout(() => {
        if (installerMode === "update") {
          setResult(updateStatus, "Firmware updated. Your Wi-Fi, saved computers, and dashboard link were kept.", "success");
          return;
        }
        flashStep.classList.add("setup-stage--done");
        pairStep.classList.remove("setup-stage--muted");
        setResult(flashStatus, "Firmware installed. Continue with step 2 below.", "success");
        if (!inviteInput.value.trim()) inviteInput.focus();
      }, 250);
    }, { once: true });
  }

  const bodyObserver = new MutationObserver((mutations) => {
    for (const mutation of mutations) {
      for (const node of mutation.addedNodes) {
        if (node.nodeType === 1 && node.tagName && node.tagName.toLowerCase() === "ewt-install-dialog") {
          attachInstallDialogWatcher(node);
        }
      }
    }
  });
  bodyObserver.observe(document.body, { childList: true });

  root.querySelectorAll("[data-mode-tab]").forEach((tab) => {
    tab.addEventListener("click", () => setMode(tab.dataset.modeTab));
  });
  root.querySelectorAll("esp-web-install-button").forEach((el) => {
    el.addEventListener("click", () => {
      lastInstallerMode = el.dataset.installer || "new";
    });
  });
  skipFlashButton.addEventListener("click", () => {
    flashStep.classList.add("setup-stage--done");
    pairStep.classList.remove("setup-stage--muted");
    setResult(flashStatus, "Skipped flashing. Continue with step 2 below.");
    if (!inviteInput.value.trim()) inviteInput.focus();
  });
  pairButton.addEventListener("click", handlePairBoard);
  showWifiButton.addEventListener("click", handleShowWifi);
  revokeConfirm.addEventListener("change", (event) => {
    recoverButton.disabled = !event.target.checked || serialBusy;
  });
  recoverButton.addEventListener("click", handleRecoverAccess);

  const saved = loadState();
  if (saved) {
    if (saved.inviteCode) inviteInput.value = saved.inviteCode;
    if (saved.status === "completed" && saved.deviceID) {
      showComplete(saved, saved.deviceID);
    } else if (saved.id) {
      showPending(saved);
      pollEnrollment(saved);
    } else if (saved.purpose === "recover") {
      setMode("recover");
      setResult(recoverResult, "Recovery was interrupted. Retry to continue.");
    } else {
      setMode("new");
      setResult(pairStatus, "Registration was interrupted. Retry to continue with the same invite.");
    }
  }
})();
