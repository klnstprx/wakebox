#include "portal.h"

#include <DNSServer.h>
#include <WebServer.h>
#include <WiFi.h>
#include <ArduinoJson.h>
#include <esp_wifi.h>

#include <cstring>
#include <atomic>
#include <freertos/FreeRTOS.h>
#include <freertos/semphr.h>

#include "enrollment.h"
#include "led.h"
#include "prefs.h"

namespace portal {

static DNSServer dns;
static WebServer server(80);
static String hotspotPassword;
static String setupDeviceId;
static String formToken;
static unsigned long setupStarted;
static const unsigned long SETUP_LIFETIME_MS = 30UL * 60UL * 1000UL;
static const unsigned long JOIN_TIMEOUT_MS = 20000;
static const unsigned long RESCAN_INTERVAL_MS = 10000;
static const uint8_t MAX_SCANS_PER_SESSION = 6;
static const uint8_t MAX_VISIBLE_NETWORKS = 20;

enum class Join : uint8_t { Idle, Connecting, Failed, Connected };
static Join joinState = Join::Idle;
static String joinSsid, joinPass;
static unsigned long joinStarted, connectedAt;

struct Network {
  String ssid;
  int32_t rssi;
  bool open;
};

static Network networks[MAX_VISIBLE_NETWORKS];
static uint8_t networkCount = 0;
static bool scanRunning = false;
static bool scanFailed = false;
static uint8_t scansStarted = 0;
static unsigned long lastScanStarted = 0;
static bool initialScanPending = true;

enum class SetupState : uint8_t { Normal, Active, Waiting };
static std::atomic<SetupState> setupState{SetupState::Normal};

enum class SerialReqKind : uint8_t { None, Info, SetupCode };
static SemaphoreHandle_t serialMu = nullptr;
static SemaphoreHandle_t serialDoneSem = nullptr;
static SerialReqKind pendingSerialReq = SerialReqKind::None;
static String pendingSerialPayload;
static String serialReplyJson;
static unsigned long pendingAutoRestartAt = 0;

static const char PAGE_HEAD[] =
    "<!doctype html><html><head><meta charset=utf-8><meta name=viewport content='width=device-width,initial-scale=1'>"
    "<meta name=color-scheme content='light dark'><title>WakeBox setup</title><style>"
    ":root{--b:#eef2f9;--s:#fff;--t:#111a2b;--m:#5b6a86;--a:#2f7ff0;--d:#dce3ef}"
    "@media(prefers-color-scheme:dark){:root{--b:#0b1220;--s:#131c2f;--t:#e6ecf5;--m:#93a3bf;--a:#5aa9ff;--d:#1f2a44}}"
    "*{box-sizing:border-box}body{margin:0;min-height:100vh;padding:20px;background:var(--b);color:var(--t);font:16px/1.5 system-ui}"
    ".c{max-width:430px;margin:20px auto;padding:22px;background:var(--s);border:1px solid var(--d);border-radius:14px}"
    "h1,h2{margin:.2em 0}.m{color:var(--m)}label{display:block;margin:14px 0 5px;font-weight:650}"
    "input,textarea,select{width:100%;padding:11px;border:1px solid var(--d);border-radius:8px;background:var(--b);color:var(--t);font:inherit}"
    "textarea{min-height:105px}button{margin-top:16px;padding:11px 16px;border:0;border-radius:8px;background:var(--a);color:#fff;font-weight:700}"
    "form+form{margin-top:26px;padding-top:20px;border-top:1px solid var(--d)}.e{color:#d64545;font-weight:650}.ok{color:#1d9f5a;font-weight:650}</style></head><body><main class=c>";

String apSsid() {
  uint64_t mac = ESP.getEfuseMac();
  char suffix[9]; snprintf(suffix, sizeof(suffix), "%08lx", (unsigned long)(mac & 0xffffffff));
  return String("WakeBox-") + suffix;
}

static String esc(const String& in) {
  String out = in; out.replace("&", "&amp;"); out.replace("<", "&lt;");
  out.replace(">", "&gt;"); out.replace("\"", "&quot;"); out.replace("'", "&#39;"); return out;
}

static bool validHostAndToken() {
  String host = server.hostHeader();
  return (host == "192.168.4.1" || host == "192.168.4.1:80") && server.arg("form_token") == formToken;
}

static void redirectRoot() { server.sendHeader("Location", "http://192.168.4.1/", true); server.send(302, "text/plain", ""); }

static String wifiFields(bool required) {
  (void)required;
  String result = "<label>Nearby Wi-Fi network</label><select name=network><option value=''>Choose a network</option>";
  for (uint8_t i = 0; i < networkCount; i++) {
    const Network& network = networks[i];
    const char* signal = network.rssi >= -60 ? "strong" : network.rssi >= -75 ? "fair" : "weak";
    result += "<option value='" + esc(network.ssid) + "'>" + esc(network.ssid) + " (" + signal + ", " + (network.open ? "open" : "secured") + ")</option>";
  }
  result += "</select>";
  result += "<details><summary>Hidden network or not listed</summary><label>Network name</label><input name=ssid maxlength=32></details>";
  result += "<label>Password (leave blank for an open network)</label><input type=password name=password maxlength=63>";
  return result;
}

static String scanStatus() {
  if (scanRunning) return "<p class=m>Looking for nearby networks… <a href='/'>refresh this list</a> in a moment.</p>";
  if (scanFailed) return "<p class=m>Could not scan for nearby networks. Enter a hidden network manually or try again.</p>";
  if (networkCount == 0) return "<p class=m>No named networks found. Enter a hidden network manually or try again.</p>";
  return "<p class=m>Select a nearby network, or enter a hidden network manually.</p>";
}

static const char PICKER_SCRIPT[] = R"JS(<script>
(() => {
  const token = document.querySelector('input[name=form_token]').value;
  const status = document.getElementById('network-status');
  let attempts = 0;
  async function update() {
    try {
      const response = await fetch('/networks?form_token=' + encodeURIComponent(token), {cache:'no-store'});
      if (!response.ok) throw new Error('unavailable');
      const result = await response.json();
      const rescan = document.querySelector('[data-rescan]');
      if (rescan) rescan.disabled = !result.can_rescan;
      const cooldown = document.querySelector('[data-scan-cooldown]');
      if (cooldown) cooldown.hidden = result.can_rescan;
      if (result.state === 'ready') {
        document.querySelectorAll('select[name=network]').forEach(select => {
          const previous = select.value;
          const placeholder = new Option('Choose a network', '');
          select.replaceChildren(placeholder);
          result.networks.forEach(network => {
            const signal = network.rssi >= -60 ? 'strong' : network.rssi >= -75 ? 'fair' : 'weak';
            select.add(new Option(network.ssid + ' (' + signal + ', ' + (network.open ? 'open' : 'secured') + ')', network.ssid));
          });
          if (result.networks.some(network => network.ssid === previous)) select.value = previous;
        });
        status.textContent = result.networks.length ? 'Select a nearby network, or enter a hidden network manually.' : 'No named networks found. Only 2.4 GHz networks are supported; you can enter a network manually.';
        if (!result.can_rescan && result.scans_remaining && ++attempts < 45) setTimeout(update, 1000);
      } else if (result.state === 'failed') {
        status.textContent = 'Could not scan for nearby networks. Use Rescan or enter the network manually.';
        if (!result.can_rescan && result.scans_remaining && ++attempts < 45) setTimeout(update, 1000);
      } else {
        status.textContent = 'Looking for nearby 2.4 GHz networks…';
        if (++attempts < 45) setTimeout(update, 1000);
      }
    } catch (_) {
      if (++attempts < 45) setTimeout(update, 1000);
    }
  }
  update();
})();
</script>)JS";

static bool containsNetwork(const String& ssid) {
  for (uint8_t i = 0; i < networkCount; i++) if (networks[i].ssid == ssid) return true;
  return false;
}

static void startScan() {
  if (scanRunning || joinState == Join::Connecting || joinState == Join::Connected || scansStarted >= MAX_SCANS_PER_SESSION) return;
  if (scansStarted != 0 && millis() - lastScanStarted < RESCAN_INTERVAL_MS) return;
  scanFailed = false;
  lastScanStarted = millis();
  scansStarted++;
  esp_wifi_scan_stop();
  WiFi.scanDelete();
  int result = WiFi.scanNetworks(true, true, false, 500);
  Serial.printf("\n[portal] scan start=%d\n", result);
  scanRunning = result == WIFI_SCAN_RUNNING;
  if (!scanRunning) scanFailed = true;
}

static void pollScan() {
  if (!scanRunning) return;
  int found = WiFi.scanComplete();
  if (found == WIFI_SCAN_RUNNING) return;
  scanRunning = false;
  scanFailed = found < 0;
  Serial.printf("\n[portal] scan complete=%d\n", found);
  if (scanFailed) esp_wifi_scan_stop();
  else networkCount = 0;
  if (found > 0) {
    for (int i = 0; i < found && networkCount < MAX_VISIBLE_NETWORKS; i++) {
      String ssid = WiFi.SSID(i);
      // An empty SSID is a hidden network; it cannot be selected safely and is
      // covered by the manual entry field.
      if (ssid.isEmpty() || containsNetwork(ssid)) continue;
      networks[networkCount++] = {ssid, WiFi.RSSI(i), WiFi.encryptionType(i) == WIFI_AUTH_OPEN};
    }
  }
  WiFi.scanDelete();
}

static void handleRescan() {
  if (!validHostAndToken()) { server.send(403, "text/plain", "forbidden"); return; }
  startScan();
  redirectRoot();
}

static void handleNetworks() {
  if (!validHostAndToken()) { server.send(403, "text/plain", "forbidden"); return; }
  StaticJsonDocument<4096> result;
  bool retryPending = scanFailed && scansStarted < 3 && joinState != Join::Connecting && joinState != Join::Connected;
  result["state"] = (initialScanPending || scanRunning || retryPending) ? "scanning" : scanFailed ? "failed" : "ready";
  result["scans_remaining"] = MAX_SCANS_PER_SESSION - scansStarted;
  result["can_rescan"] = !initialScanPending && !scanRunning && scansStarted < MAX_SCANS_PER_SESSION && millis() - lastScanStarted >= RESCAN_INTERVAL_MS && joinState != Join::Connecting && joinState != Join::Connected;
  JsonArray list = result.createNestedArray("networks");
  for (uint8_t i = 0; i < networkCount; ++i) {
    JsonObject network = list.createNestedObject();
    network["ssid"] = networks[i].ssid;
    network["rssi"] = networks[i].rssi;
    network["open"] = networks[i].open;
  }
  String body; serializeJson(result, body);
  server.sendHeader("Cache-Control", "no-store");
  server.send(200, "application/json", body);
}

static String hidden(const String& action) {
  return "<input type=hidden name=form_token value='" + formToken + "'><input type=hidden name=action value='" + action + "'>";
}

static void handleRoot() {
  String body = PAGE_HEAD;
  body += "<h1>WakeBox setup</h1><p class=m>Setup network: <strong>" + apSsid() + "</strong></p>";
  body += "<div id=network-status role=status>" + scanStatus() + "</div>";
  if (scansStarted < MAX_SCANS_PER_SESSION) {
    bool cooldown = scanRunning || initialScanPending || (scansStarted && millis() - lastScanStarted < RESCAN_INTERVAL_MS);
    body += "<form method=post action=/scan>" + hidden("rescan") + "<button data-rescan" + (cooldown ? String(" disabled") : String("")) + ">Rescan nearby networks</button></form>";
    if (cooldown) body += "<p class=m data-scan-cooldown>Scanning or waiting between scans. <noscript><a href='/'>Refresh this page</a> before entering setup details to rescan.</noscript></p>";
  }
  if (!prefs::enrolled()) {
    if (prefs::hasPendingEnrollment() && prefs::pendingEnrollment().purpose == "register") {
      body += "<h2>Connect to your Wi-Fi</h2><p class=ok>Pairing code received over USB. Choose your 2.4 GHz home Wi-Fi below to finish setup.</p><form method=post action=/save>";
      body += hidden("register") + wifiFields(true);
      body += "<details><summary>Enter a pairing code manually</summary><label>Pairing code (starts with WB1.)</label><textarea name=setup_code></textarea></details>";
      body += "<button>Connect and finish</button></form>";
    } else {
      body += "<h2>Register this board</h2><p>Enter Wi-Fi details and paste the pairing code from the setup page.</p><form method=post action=/save>";
      body += hidden("register") + wifiFields(true);
      body += "<label>Pairing code (starts with WB1.)</label><textarea name=setup_code required></textarea><button>Save and register</button></form>";
    }
    if (!prefs::recoverySecret().isEmpty()) {
      body += "<p class=m>A previous registration may have completed without a response. Use Recover access in the setup page if registration cannot finish.</p>";
    }
  } else {
    body += "<h2>Change Wi-Fi</h2><p>This keeps dashboard access and device credentials.</p><form method=post action=/save>";
    body += hidden("wifi") + wifiFields(true) + "<button>Save Wi-Fi</button></form>";
    body += "<form method=post action=/save><h2>Recover access</h2><p>This preserves targets and Wi-Fi, and revokes every old dashboard link.</p>";
    body += hidden("recover") + "<label>Recovery setup code</label><textarea name=setup_code required></textarea>";
    body += "<label><input style='width:auto' type=checkbox name=confirm value=yes required> Revoke all previous access</label><button>Recover access</button></form>";
  }
  body += PICKER_SCRIPT;
  body += "</main></body></html>";
  server.send(200, "text/html", body);
}

static void errorPage(const String& message) {
  server.send(400, "text/html", String(PAGE_HEAD) + "<h1>Could not save</h1><p class=e>" + esc(message) + "</p><p><a href='/'>Try again</a></p></main></body></html>");
}

static void connectingPage() {
  server.send(200, "text/html", String(PAGE_HEAD) + "<meta http-equiv=refresh content='2;url=/status'><h1>Connecting…</h1><p>Keep this page open while the board checks Wi-Fi and saves setup.</p></main></body></html>");
}

static bool applySetupCode(const String& rawInput, const String& expectedAction,
                           bool requireConfirm, bool confirmed, String& errOut,
                           String& purposeOut, String& deviceIdOut, String& enrollmentIdOut) {
  String rawCode = rawInput;
  rawCode.trim();
  if (!rawCode.startsWith("WB1.")) {
    errOut = "Use the pairing code beginning WB1. from the relay setup page. An invite code will not work here.";
    return false;
  }
  enrollment::SetupCode code;
  if (!enrollment::parseSetupCode(rawCode, code)) {
    errOut = "That setup code is incomplete or invalid. Copy the full code beginning WB1. from the relay setup page and try again.";
    return false;
  }
  if (!expectedAction.isEmpty() && code.purpose != expectedAction) {
    errOut = expectedAction == "register"
        ? "This is a recovery setup code. Create a registration setup code in the relay setup page."
        : "This is a registration setup code. Create a recovery setup code in the relay setup page.";
    return false;
  }
  if (code.purpose == "register" && prefs::enrolled()) {
    errOut = "This board is already registered. Use recovery.";
    return false;
  }
  if (code.purpose == "recover") {
    if (requireConfirm && !confirmed) {
      errOut = "Confirm that old access will be revoked.";
      return false;
    }
    if (prefs::recoverySecret().isEmpty()) {
      errOut = "This board has no recovery credentials. A full erase requires new registration and recreating targets.";
      return false;
    }
  }

  if (prefs::hasPendingEnrollment()) {
    prefs::PendingEnrollment current = prefs::pendingEnrollment();
    if (current.enrollmentId == code.enrollmentId) {
      if (current.purpose != code.purpose || current.relayOrigin != code.relayOrigin || current.setupSecret != code.setupSecret) {
        errOut = "This enrollment ID has different setup details. Create a new setup code in the relay setup page.";
        return false;
      }
      // Keep the original proposed credentials: the relay retries must use
      // the same polling token and recovery secret to stay idempotent.
      purposeOut = current.purpose;
      deviceIdOut = current.deviceId;
      enrollmentIdOut = current.enrollmentId;
      return true;
    }
    if (!(current.purpose == "register" && code.purpose == "recover")) {
      errOut = "A different enrollment is already pending. Finish it before creating another.";
      return false;
    }
    prefs::PendingEnrollment pending = enrollment::proposed(code);
    if (pending.deviceId.isEmpty() || pending.recoverySecret.isEmpty()) {
      errOut = "Recovery credentials are incomplete.";
      return false;
    }
    prefs::replacePendingForRecovery(pending);
    purposeOut = pending.purpose;
    deviceIdOut = pending.deviceId;
    enrollmentIdOut = pending.enrollmentId;
    return true;
  }

  prefs::PendingEnrollment pending = enrollment::proposed(code);
  if (pending.deviceId.isEmpty() || pending.recoverySecret.isEmpty()) {
    errOut = "Recovery credentials are incomplete.";
    return false;
  }
  prefs::savePendingEnrollment(pending);
  purposeOut = pending.purpose;
  deviceIdOut = pending.deviceId;
  enrollmentIdOut = pending.enrollmentId;
  return true;
}

static void handleSave() {
  if (!validHostAndToken()) { server.send(403, "text/plain", "forbidden"); return; }
  String action = server.arg("action");
  if (action != "wifi" && action != "register" && action != "recover") { errorPage("Unknown setup action."); return; }
  if (action == "wifi" && !prefs::enrolled()) { errorPage("Register the board first."); return; }

  String manualSsid = server.arg("ssid");
  String ssid = manualSsid.isEmpty() ? server.arg("network") : manualSsid;
  String pass = server.arg("password");
  if (ssid.isEmpty()) {
    if (!prefs::wifiSsid().isEmpty() && action == "recover") { ssid = prefs::wifiSsid(); pass = prefs::wifiPass(); }
    else { errorPage("Choose a nearby network or enter the name of a hidden network."); return; }
  }
  if (ssid.length() > 32 || pass.length() > 63) { errorPage("The Wi-Fi network name or password is too long."); return; }

  if (action != "wifi") {
    String rawCode = server.arg("setup_code");
    rawCode.trim();
    if (action == "recover" && server.arg("confirm") != "yes") {
      errorPage("Confirm that old access will be revoked.");
      return;
    }
    if (rawCode.isEmpty()) {
      if (prefs::hasPendingEnrollment() && prefs::pendingEnrollment().purpose == action) {
        if (action == "recover" && prefs::recoverySecret().isEmpty()) {
          errorPage("This board has no recovery credentials. A full erase requires new registration and recreating targets.");
          return;
        }
      } else {
        errorPage(action == "register"
            ? "Pair the board on the setup page first, or paste the pairing code starting with WB1."
            : "Paste the recovery setup code starting with WB1. from the setup page.");
        return;
      }
    } else {
      String err, purpose, devId, enrId;
      if (!applySetupCode(rawCode, action, action == "recover", server.arg("confirm") == "yes", err, purpose, devId, enrId)) {
        errorPage(err);
        return;
      }
    }
  }

  joinSsid = ssid; joinPass = pass; joinStarted = millis(); joinState = Join::Connecting;
  setLedMode(LedMode::Connecting); connectingPage();
  WiFi.begin(joinSsid.c_str(), joinPass.c_str());
}

static void handleStatus() {
  if (joinState == Join::Connecting) { connectingPage(); return; }
  if (joinState == Join::Failed) { errorPage("The board could not join that 2.4 GHz network. Check its name and password."); return; }
  if (joinState == Join::Connected) { server.send(200, "text/html", String(PAGE_HEAD) + "<h1>Saved</h1><p>Reconnect to your normal network and return to the original setup tab.</p></main></body></html>"); return; }
  redirectRoot();
}

static void pollJoin() {
  if (joinState != Join::Connecting) return;
  if (WiFi.status() == WL_CONNECTED) {
    prefs::setWifi(joinSsid, joinPass); prefs::setWifiOk(); joinState = Join::Connected; connectedAt = millis(); return;
  }
  if (millis() - joinStarted > JOIN_TIMEOUT_MS) { WiFi.disconnect(); joinState = Join::Failed; setLedMode(LedMode::ApMode); }
}

void init() {
  if (!serialMu) serialMu = xSemaphoreCreateMutex();
  if (!serialDoneSem) serialDoneSem = xSemaphoreCreateBinary();
}

static bool dispatchSerialRequest(SerialReqKind kind, const String& payload, String& replyOut) {
  if (!serialMu || !serialDoneSem) return false;
  if (xSemaphoreTake(serialMu, pdMS_TO_TICKS(1500)) != pdTRUE) return false;
  while (xSemaphoreTake(serialDoneSem, 0) == pdTRUE) {}
  pendingSerialReq = kind;
  pendingSerialPayload = payload;
  serialReplyJson = "";
  xSemaphoreGive(serialMu);

  bool done = xSemaphoreTake(serialDoneSem, pdMS_TO_TICKS(1500)) == pdTRUE;
  if (xSemaphoreTake(serialMu, pdMS_TO_TICKS(500)) == pdTRUE) {
    if (done) replyOut = serialReplyJson;
    if (pendingSerialReq != SerialReqKind::None) {
      pendingSerialReq = SerialReqKind::None;
      pendingSerialPayload = "";
    }
    xSemaphoreGive(serialMu);
  }
  return done && !replyOut.isEmpty();
}

static void processSerialRequest() {
  if (!serialMu || !serialDoneSem) return;
  if (xSemaphoreTake(serialMu, 0) != pdTRUE) return;
  SerialReqKind kind = pendingSerialReq;
  String payload = pendingSerialPayload;
  if (kind == SerialReqKind::None) {
    xSemaphoreGive(serialMu);
    return;
  }
  pendingSerialReq = SerialReqKind::None;
  pendingSerialPayload = "";
  xSemaphoreGive(serialMu);

  StaticJsonDocument<512> resp;
  if (kind == SerialReqKind::Info) {
    bool hasPending = prefs::hasPendingEnrollment();
    String devId = prefs::deviceId();
    if (!devId.isEmpty()) setupDeviceId = devId;
    resp["version"] = 1;
    resp["firmware_version"] = WAKEBOX_VERSION;
    resp["setup_state"] = "active";
    resp["hotspot_ssid"] = apSsid();
    resp["hotspot_password"] = hotspotPassword;
    resp["portal_address"] = "http://192.168.4.1/";
    resp["device_id"] = setupDeviceId;
    resp["enrolled"] = prefs::enrolled();
    resp["has_pending"] = hasPending;
    resp["pending_enrollment_id"] = hasPending ? prefs::pendingEnrollment().enrollmentId : "";
    resp["has_wifi"] = !prefs::wifiSsid().isEmpty();
  } else if (kind == SerialReqKind::SetupCode) {
    String err, purpose, devId, enrId;
    bool ok = applySetupCode(payload, "", false, true, err, purpose, devId, enrId);
    resp["version"] = 1;
    resp["cmd"] = "setup_code";
    resp["ok"] = ok;
    if (ok) {
      if (!devId.isEmpty()) setupDeviceId = devId;
      bool autoRestarting = (purpose == "recover" && !prefs::wifiSsid().isEmpty());
      if (autoRestarting) pendingAutoRestartAt = millis() + 600;
      resp["purpose"] = purpose;
      resp["enrollment_id"] = enrId;
      resp["device_id"] = devId;
      resp["auto_restarting"] = autoRestarting;
    } else {
      resp["error"] = err;
    }
  }

  String out;
  serializeJson(resp, out);
  if (xSemaphoreTake(serialMu, pdMS_TO_TICKS(500)) == pdTRUE) {
    serialReplyJson = out;
    xSemaphoreGive(serialMu);
  }
  xSemaphoreGive(serialDoneSem);
}

void handleSerial() {
  static char command[640];
  static size_t commandLength = 0;
  static bool discardCommand = false;

  while (Serial.available()) {
    char c = (char)Serial.read();
    if (c == '\r') continue;
    if (c != '\n') {
      if (commandLength < sizeof(command) - 1 && !discardCommand) command[commandLength++] = c;
      else discardCommand = true;
      continue;
    }

    command[commandLength] = '\0';
    if (!discardCommand && strcmp(command, "WB_SETUP_INFO") == 0) {
      SetupState state = setupState;
      if (state == SetupState::Active) {
        String reply;
        if (dispatchSerialRequest(SerialReqKind::Info, "", reply)) {
          Serial.printf("\n%s\n", reply.c_str());
        } else {
          Serial.printf("\n{\"version\":1,\"firmware_version\":\"%s\",\"setup_state\":\"active\",\"hotspot_ssid\":\"%s\",\"hotspot_password\":\"%s\",\"portal_address\":\"http://192.168.4.1/\",\"device_id\":\"%s\"}\n",
                        WAKEBOX_VERSION, apSsid().c_str(), hotspotPassword.c_str(), setupDeviceId.c_str());
        }
      } else if (state == SetupState::Waiting) {
        Serial.printf("\n{\"version\":1,\"firmware_version\":\"%s\",\"setup_state\":\"waiting\"}\n", WAKEBOX_VERSION);
      } else {
        Serial.printf("\n{\"version\":1,\"firmware_version\":\"%s\",\"setup_state\":\"normal\"}\n", WAKEBOX_VERSION);
      }
    } else if (!discardCommand && strncmp(command, "WB_SETUP_CODE ", 14) == 0) {
      SetupState state = setupState;
      if (state != SetupState::Active) {
        Serial.println("\n{\"version\":1,\"cmd\":\"setup_code\",\"ok\":false,\"error\":\"setup_not_active\"}");
      } else {
        String reply;
        if (dispatchSerialRequest(SerialReqKind::SetupCode, String(command + 14), reply)) {
          Serial.printf("\n%s\n", reply.c_str());
        } else {
          Serial.println("\n{\"version\":1,\"cmd\":\"setup_code\",\"ok\":false,\"error\":\"timeout\"}");
        }
      }
    } else if (discardCommand && strncmp(command, "WB_SETUP_CODE", 13) == 0) {
      Serial.println("\n{\"version\":1,\"cmd\":\"setup_code\",\"ok\":false,\"error\":\"command_too_long\"}");
    }
    commandLength = 0;
    discardCommand = false;
  }
}

void setWaiting() { setupState = SetupState::Waiting; }

[[noreturn]] void run() {
  // Keep first-run setup alive across a USB serial reconnect, which resets
  // many ESP32 development boards. The request is cleared only after a
  // successful Wi-Fi save or the normal setup timeout below.
  prefs::requestSetup();
  prefs::markSetupSeen(); setLedMode(LedMode::ApMode);
  hotspotPassword = enrollment::randomSecret().substring(0, 16);
  setupDeviceId = prefs::deviceId();
  formToken = enrollment::randomSecret(); setupStarted = millis();
  WiFi.persistent(false); WiFi.setAutoReconnect(false);
  if (!WiFi.mode(WIFI_AP_STA)) Serial.println("[portal] Wi-Fi mode initialization failed");
  esp_wifi_set_storage(WIFI_STORAGE_RAM);
  WiFi.disconnect(false, true);
  if (!WiFi.softAP(apSsid().c_str(), hotspotPassword.c_str())) Serial.println("[portal] softAP failed");
  dns.start(53, "*", WiFi.softAPIP());
  server.on("/", HTTP_GET, handleRoot); server.on("/save", HTTP_POST, handleSave); server.on("/status", HTTP_GET, handleStatus);
  server.on("/scan", HTTP_POST, handleRescan);
  server.on("/networks", HTTP_GET, handleNetworks);
  server.on("/hotspot-detect.html", HTTP_GET, redirectRoot); server.on("/generate_204", HTTP_GET, redirectRoot);
  server.on("/connecttest.txt", HTTP_GET, redirectRoot); server.on("/ncsi.txt", HTTP_GET, redirectRoot); server.onNotFound(redirectRoot); server.begin();
  setupState = SetupState::Active;
  for (;;) {
    dns.processNextRequest(); server.handleClient(); pollScan(); pollJoin();
    processSerialRequest();
    if (pendingAutoRestartAt != 0 && (long)(millis() - pendingAutoRestartAt) >= 0) {
      prefs::clearSetupRequest();
      Serial.flush();
      ESP.restart();
    }
    if (initialScanPending && millis() - setupStarted >= 500) {
      initialScanPending = false; startScan();
    } else if (scanFailed && scansStarted < 3 && millis() - lastScanStarted >= RESCAN_INTERVAL_MS && joinState != Join::Connecting) {
      startScan();
    }
    if (joinState == Join::Connected && millis() - connectedAt > 2500) { prefs::clearSetupRequest(); ESP.restart(); }
    if (millis() - setupStarted > SETUP_LIFETIME_MS) {
      WiFi.softAPdisconnect(true); prefs::clearSetupRequest();
      if (prefs::enrolled()) ESP.restart();
      setLedMode(LedMode::Idle);
      setWaiting();
      for (;;) delay(20);
    }
    delay(2);
  }
}

}  // namespace portal
