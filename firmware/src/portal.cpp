#include "portal.h"

#include <DNSServer.h>
#include <WebServer.h>
#include <WiFi.h>

#include "led.h"
#include "prefs.h"

namespace portal {

// The portal pages mirror the WakeBox PWA (same palette, system font, card,
// accent button, brand mark) while staying fully self-contained: no JS, no
// external assets — the AP has no upstream internet, so nothing can be fetched.
// NEVER echo user input back into these pages.
//
// Pages used as snprintf format strings must double every literal '%' ('%%').
// The shared macros below are deliberately percent-free (the card width uses vw
// math, not '%'), so they're safe to drop into a format string and a plain page
// alike.

// Brand mark: the same rounded blue power-tile as the PWA favicon. Attributes
// are quoted (matching favicon.svg) — an unquoted value before "/>" would pull
// the slash into the value (fill="#2f7ff0/" → invalid → black tile).
#define BRAND_SVG \
  "<svg viewBox=\"0 0 512 512\" aria-hidden=\"true\">" \
  "<rect width=\"512\" height=\"512\" rx=\"96\" fill=\"#2f7ff0\"/>" \
  "<g fill=\"none\" stroke=\"#fff\" stroke-width=\"48\" stroke-linecap=\"round\">" \
  "<path d=\"M325 158 A120 120 0 1 1 187 158\"/><path d=\"M256 100 V236\"/></g></svg>"

// Document head + shared CSS: the PWA's light/dark token palette, layout, card,
// and brand styling. Leaves <style> open so each page appends its own rules.
#define PORTAL_HEAD \
  "<!DOCTYPE html><html lang=en><head><meta charset=utf-8>" \
  "<meta name=viewport content=\"width=device-width,initial-scale=1,viewport-fit=cover\">" \
  "<meta name=color-scheme content=\"light dark\"><title>WakeBox setup</title><style>" \
  ":root{--bg:#eef2f9;--sf:#fff;--bd:#dce3ef;--tx:#111a2b;--dm:#5b6a86;--ac:#2f7ff0;--ap:#2566c9;--oc:#fff}" \
  "@media(prefers-color-scheme:dark){:root{--bg:#0b1220;--sf:#131c2f;--bd:#1f2a44;--tx:#e6ecf5;--dm:#93a3bf;--ac:#5aa9ff;--ap:#3d8ad6;--oc:#06111f}}" \
  "*{box-sizing:border-box}" \
  "body{margin:0;min-height:100vh;display:grid;place-items:center;padding:1.25rem;" \
  "background:var(--bg);color:var(--tx);font:16px/1.5 system-ui,-apple-system,\"Segoe UI\",Roboto,sans-serif}" \
  ".card{width:min(23rem,100vw - 2.5rem);background:var(--sf);border:1px solid var(--bd);border-radius:14px;padding:1.4rem}" \
  ".brand{display:flex;align-items:center;gap:.5rem;margin-bottom:1.2rem}" \
  ".brand svg{width:26px;height:26px;flex:none}.brand b{font-size:1.15rem}" \
  "h2{margin:0 0 .35rem;font-size:1.2rem}"

static const char FORM_PAGE[] PROGMEM =
    PORTAL_HEAD
    // FORM_PAGE-only rules. '%' is doubled here — this is an snprintf format string.
    ".dev{margin:0 0 1.1rem;color:var(--dm);font-size:.82rem;font-family:ui-monospace,Menlo,monospace}"
    "label{display:block;margin:.85rem 0 .3rem;color:var(--dm);font-size:.85rem;font-weight:600}"
    "input{display:block;width:100%%;padding:.65rem .75rem;color:var(--tx);background:var(--bg);"
    "border:1px solid var(--bd);border-radius:8px;font:inherit}"
    "input:focus{outline:none;border-color:var(--ac)}"
    "button{width:100%%;margin-top:1.2rem;padding:.7rem 1rem;color:var(--oc);background:var(--ac);"
    "border:0;border-radius:8px;font:inherit;font-weight:600}"
    "button:active{background:var(--ap)}"
    ".n{margin:1.1rem 0 0;color:var(--dm);font-size:.82rem}"
    ".e{margin:.7rem 0 0;color:#d64545;font-size:.9rem;font-weight:600}"
    "</style></head><body>"
    "<div class=card>"
    "<div class=brand>" BRAND_SVG "<b>WakeBox</b></div>"
    "<h2>Connect to Wi-Fi</h2>"
    "<p class=dev>Device %s</p>"  // device id
    "%s"                          // error slot (empty, or ERR_LINE)
    "<form method=POST action=/save>"
    "<label>Wi-Fi network<input name=ssid maxlength=32 autofocus></label>"
    "<label>Password<input type=password name=password maxlength=63></label>"
    "<button type=submit>Save &amp; connect</button></form>"
    "<p class=n>2.4 GHz networks only.</p>"
    "</div></body></html>";

static const char ERR_LINE[] PROGMEM =
    "<p class=e>Enter a Wi-Fi network name.</p>";

// Shown the moment /save kicks off the join, and re-served by /status while the
// attempt is still in flight. The <meta refresh> re-polls /status every 2s, so
// the page advances itself to the success/failure page with no JS. The single
// %s slot takes the HTML-escaped SSID. '%' is doubled (snprintf format string).
static const char CONNECTING_PAGE[] PROGMEM =
    PORTAL_HEAD
    "p{margin:0;color:var(--dm)}"
    ".sp{width:30px;height:30px;margin:.2rem 0 1.1rem;border-radius:50%%;"
    "border:3px solid var(--bd);border-top-color:var(--ac);animation:spin .9s linear infinite}"
    "@keyframes spin{to{transform:rotate(360deg)}}"
    "@media(prefers-reduced-motion:reduce){.sp{animation:none}}"
    "</style>"
    "<meta http-equiv=\"refresh\" content=\"2;url=/status\">"
    "</head><body>"
    "<div class=card>"
    "<div class=brand>" BRAND_SVG "<b>WakeBox</b></div>"
    "<div class=sp></div>"
    "<h2>Connecting to %s&hellip;</h2>"
    "<p>Checking your Wi-Fi&mdash;this can take a few seconds. Keep this page open.</p>"
    "</div></body></html>";

// Served by /status after the join fails. No <meta refresh> — the polling stops
// here and the user retries via the Try-again link. %s slots: escaped SSID, then
// a reason-specific hint (failHint, contains only safe HTML entities).
static const char FAILED_PAGE[] PROGMEM =
    PORTAL_HEAD
    "p{margin:.5rem 0 0;color:var(--dm)}"
    ".eh{color:#d64545}"
    ".btn{display:block;margin-top:1.3rem;padding:.7rem 1rem;text-align:center;color:var(--oc);"
    "background:var(--ac);border-radius:8px;text-decoration:none;font-weight:600}"
    "</style></head><body>"
    "<div class=card>"
    "<div class=brand>" BRAND_SVG "<b>WakeBox</b></div>"
    "<h2 class=eh>Couldn&rsquo;t connect</h2>"
    "<p>Couldn&rsquo;t connect to &lsquo;%s&rsquo;. %s</p>"
    "<a class=btn href=\"/\">Try again</a>"
    "</div></body></html>";

// Served by /status once the join succeeds and creds are persisted; the device
// reboots a moment later into the normal STA flow. %s = escaped SSID.
static const char SAVED_PAGE[] PROGMEM =
    PORTAL_HEAD
    "p{margin:0;color:var(--dm)}"
    "</style></head><body>"
    "<div class=card>"
    "<div class=brand>" BRAND_SVG "<b>WakeBox</b></div>"
    "<h2>&#10003; Connected to %s</h2>"
    "<p>Your WakeBox is finishing setup. You can close this page.</p>"
    "</div></body></html>";

// iOS/macOS probe Apple's "Success" page; returning anything else (here a
// meta-refresh to the portal root) triggers the captive popup.
static const char APPLE_PAGE[] PROGMEM =
    "<!DOCTYPE html><html><head>"
    "<meta http-equiv=\"refresh\" content=\"0;url=http://192.168.4.1/\">"
    "</head><body></body></html>";

// Headroom for the interpolated device ID (e.g. "WB-3f9a01c2"); generous so
// snprintf never truncates the HTML regardless of ID length.
static const size_t DEVICE_ID_HEADROOM = 64;

// An SSID is at most 32 chars; each can expand to "&quot;" (6 chars) once
// HTML-escaped, so this bounds any escaped SSID we interpolate into a page.
static const size_t ESCAPED_SSID_MAX = 32 * 6 + 1;

// How long the join may run before we give up. Auto-reconnect is off (see run),
// so a wrong password fails on the first handshake timeout well inside this;
// the timeout is just the backstop for an attempt that never reports anything.
static const unsigned long JOIN_TIMEOUT_MS = 20000;

// Escape the five HTML-significant characters so user-supplied SSIDs are safe
// to render into a page. Writes into out[0..outLen) and always NUL-terminates;
// truncates rather than overflowing. SSIDs are <=32 chars, so with
// ESCAPED_SSID_MAX-sized buffers truncation never actually triggers.
static void htmlEscape(const String& in, char* out, size_t outLen) {
  size_t w = 0;
  for (size_t i = 0; i < in.length() && w + 1 < outLen; i++) {
    const char* rep = nullptr;
    switch (in[i]) {
      case '&': rep = "&amp;"; break;
      case '<': rep = "&lt;"; break;
      case '>': rep = "&gt;"; break;
      case '"': rep = "&quot;"; break;
      case '\'': rep = "&#39;"; break;
      default: break;
    }
    if (rep) {
      size_t rl = strlen(rep);
      if (w + rl + 1 > outLen) break;  // no room for the entity + NUL
      memcpy(out + w, rep, rl);
      w += rl;
    } else {
      out[w++] = in[i];
    }
  }
  out[w] = '\0';
}

// MUST stay in lockstep with deviceAPSSID in relay/internal/api/setup.go — the
// relay's setup page tells the user which Wi-Fi network to join.
// Algorithm: "WakeBox-" + everything after the "WB-" prefix.
String apSsid(const String& deviceId) {
  String suffix = deviceId;
  if (deviceId.startsWith("WB-")) {
    suffix = deviceId.substring(3);
  }
  return String("WakeBox-") + suffix;
}

static DNSServer dns;
static WebServer server(80);

// Device ID interpolated once at run() entry; held for the portal's lifetime.
static String formPage;

// Scratch buffer for rendering the dynamic pages. File-scope, NOT stack: these
// renders run deep inside WebServer::handleClient() on the ~8 KB Arduino
// loopTask, and a rendered page is ~2 KB. A stack buffer that large overflows
// the task stack at that depth and trips a stack-canary panic (observed on
// hardware). The portal services one request at a time in run()'s loop, so a
// single shared static buffer is safe — there is no reentrancy. Sized for the
// largest page (FORM_PAGE) plus its interpolated slots.
static char pageBuf[sizeof(FORM_PAGE) + 2 * ESCAPED_SSID_MAX + DEVICE_ID_HEADROOM + 128];

// --- Non-blocking join state machine ----------------------------------------
// /save can't block while it waits for the join: a 20 s-long captive request
// dies when the single radio's STA scan hops channels and drops the soft-AP
// link, and the user just sees a frozen page. Instead /save kicks off the join
// and returns the Connecting page immediately; the join advances in run()'s
// loop (pollJoin) and the phone polls /status (via <meta refresh>) for the
// result. This gives a live spinner, a fast and specific failure, and keeps
// every captive request short.
enum class Join : uint8_t { Idle, Connecting, Failed, Connected };
static Join joinState = Join::Idle;
static String joinSsid;  // raw; HTML-escaped at render time
static String joinPass;
static unsigned long joinStart = 0;
static unsigned long connectedAt = 0;

// Written from the WiFi event task, read in the loop. The reason of the last
// STA disconnect surfaces credential failures here (e.g. 15 =
// 4WAY_HANDSHAKE_TIMEOUT for a wrong password, 201 = NO_AP_FOUND).
static volatile uint8_t disconnectReason = 0;
static volatile bool sawDisconnect = false;

static void onStaDisconnect(WiFiEvent_t event, WiFiEventInfo_t info) {
  disconnectReason = info.wifi_sta_disconnected.reason;
  sawDisconnect = true;
}

// Map an esp_wifi disconnect reason to a user-facing hint. Returns only static
// strings containing safe HTML entities (no user input), so it's safe to drop
// straight into FAILED_PAGE.
static const char* failHint(uint8_t reason) {
  switch (reason) {
    case 201:  // NO_AP_FOUND
      return "We couldn&rsquo;t find that network. Check the name, and that it&rsquo;s 2.4 GHz.";
    case 2:    // AUTH_EXPIRE
    case 14:   // MIC_FAILURE
    case 15:   // 4WAY_HANDSHAKE_TIMEOUT — the classic wrong-password signature
    case 202:  // AUTH_FAIL
    case 204:  // HANDSHAKE_TIMEOUT
      return "That looks like the wrong Wi-Fi password.";
    default:
      return "Check the network name and password (2.4 GHz only).";
  }
}

static void sendRedirect() {
  // Absolute URL: the requested Host is a hijacked public domain, so a relative
  // Location would resolve against that domain, not the AP.
  server.sendHeader("Location", "http://192.168.4.1/", true);
  server.send(302, "text/plain", "");
}

static void handleRoot() {
  server.send(200, "text/html", formPage);
}

// Re-render the setup form with an error slot (only the static "enter a network
// name" line today — join failures now render on /status, not the form).
static void sendFormWithError(const char* errSlot) {
  snprintf(pageBuf, sizeof(pageBuf), FORM_PAGE, prefs::deviceId().c_str(), errSlot);
  server.send(200, "text/html", pageBuf);
}

static void sendConnectingPage() {
  char e[ESCAPED_SSID_MAX];
  htmlEscape(joinSsid, e, sizeof(e));
  snprintf(pageBuf, sizeof(pageBuf), CONNECTING_PAGE, e);
  server.send(200, "text/html", pageBuf);
}

static void handleSave() {
  String ssid = server.arg("ssid");
  String pass = server.arg("password");
  // Trim leading/trailing whitespace from the SSID only. An accidental trailing
  // space (mobile autocomplete) is a common cause of a spurious NO_AP_FOUND.
  // Internal spaces are preserved ("My Home Network" is valid). The password is
  // left byte-exact: it may legitimately contain edge whitespace and it's
  // masked, so silently trimming could break a login the user can't see to fix.
  ssid.trim();
  if (ssid.length() == 0) {
    sendFormWithError(ERR_LINE);
    return;
  }

  // Arm the state machine, then respond BEFORE touching the radio: sending the
  // Connecting page first ensures it reaches the phone before WiFi.begin()'s
  // scan starts hopping channels and briefly disturbs the soft-AP link. The
  // join itself proceeds in run()'s loop via pollJoin(); /status reports it.
  joinSsid = ssid;
  joinPass = pass;
  joinStart = millis();
  sawDisconnect = false;
  disconnectReason = 0;
  joinState = Join::Connecting;

  setLedMode(LedMode::Connecting);
  sendConnectingPage();
  Serial.printf("[portal] validating creds for '%s'\n", joinSsid.c_str());
  WiFi.begin(joinSsid.c_str(), joinPass.c_str());
}

// The QR-flow connection check: report the live join state. Connecting re-polls
// itself (meta refresh); Failed/Connected are terminal pages with no refresh.
static void handleStatus() {
  char e[ESCAPED_SSID_MAX];
  htmlEscape(joinSsid, e, sizeof(e));
  switch (joinState) {
    case Join::Connecting:
      sendConnectingPage();
      return;
    case Join::Failed:
      snprintf(pageBuf, sizeof(pageBuf), FAILED_PAGE, e, failHint(disconnectReason));
      server.send(200, "text/html", pageBuf);
      return;
    case Join::Connected:
      snprintf(pageBuf, sizeof(pageBuf), SAVED_PAGE, e);
      server.send(200, "text/html", pageBuf);
      return;
    default:  // Idle: nothing in progress — send them to the form.
      sendRedirect();
      return;
  }
}

// Advance the join state machine; called every loop iteration. Does nothing
// unless a join is in flight.
static void pollJoin() {
  if (joinState != Join::Connecting) {
    return;
  }
  if (WiFi.status() == WL_CONNECTED) {
    // Creds proven good: persist + mark wifi_ok so main.cpp's failover treats
    // the next join as a known-good retry. run()'s loop reboots us into the
    // normal STA -> NTP -> pair -> poll flow after a short grace so /status can
    // show success at least once.
    prefs::setWifi(joinSsid, joinPass);
    prefs::setWifiOk();
    joinState = Join::Connected;
    connectedAt = millis();
    Serial.printf("\n[portal] connected, ip=%s — creds saved\n",
                  WiFi.localIP().toString().c_str());
    return;
  }
  // Auto-reconnect is off, so one disconnect event is decisive; the timeout is
  // the backstop. Tear down the STA side — the soft-AP + portal stay up so the
  // user retries from the /status "Try again" link.
  if (sawDisconnect || millis() - joinStart > JOIN_TIMEOUT_MS) {
    joinState = Join::Failed;
    Serial.printf("\n[portal] join failed (reason=%u) — portal stays up\n",
                  (unsigned)disconnectReason);
    WiFi.disconnect();
    setLedMode(LedMode::ApMode);
  }
}

static void handleApple() {
  server.send(200, "text/html", APPLE_PAGE);
}

void run(const String& ssid) {
  setLedMode(LedMode::ApMode);

  // Build the blank form once into the heap String formPage (handleRoot serves
  // it on every GET /). Rendered via the shared pageBuf scratch buffer; the
  // String copy then owns the HTML for the portal's lifetime.
  snprintf(pageBuf, sizeof(pageBuf), FORM_PAGE, prefs::deviceId().c_str(), "");
  formPage = pageBuf;

  // AP_STA (not AP): the soft-AP carries the captive portal while a station join
  // runs in parallel to validate the entered creds before we persist or reboot.
  WiFi.mode(WIFI_AP_STA);
  // One decisive attempt: without this the core auto-retries a failed handshake
  // for the full timeout, so a wrong password would take ~20s to surface
  // instead of ~5s. persistent(false): prefs owns the creds, not the WiFi lib's
  // own NVS, so don't let begin() write them to flash on every attempt.
  WiFi.setAutoReconnect(false);
  WiFi.persistent(false);
  WiFi.onEvent(onStaDisconnect, ARDUINO_EVENT_WIFI_STA_DISCONNECTED);

  // Open network, default config — AP IP is 192.168.4.1 (no softAPConfig).
  bool ok = WiFi.softAP(ssid.c_str());
  Serial.printf("[portal] softAP '%s' %s, ip=%s\n", ssid.c_str(),
                ok ? "up" : "FAILED", WiFi.softAPIP().toString().c_str());

  dns.start(53, "*", WiFi.softAPIP());  // wildcard hijack: every name -> AP IP

  server.on("/", HTTP_GET, handleRoot);
  server.on("/save", HTTP_POST, handleSave);
  server.on("/status", HTTP_GET, handleStatus);
  server.on("/hotspot-detect.html", HTTP_GET, handleApple);  // iOS/macOS
  server.on("/generate_204", HTTP_GET, sendRedirect);        // Android
  server.on("/connecttest.txt", HTTP_GET, sendRedirect);     // Windows
  server.on("/ncsi.txt", HTTP_GET, sendRedirect);            // Windows
  server.on("/canonical.html", HTTP_GET, sendRedirect);      // Mozilla
  server.onNotFound(sendRedirect);
  server.begin();

  // Both servers are poll-driven; the delay yields to the Wi-Fi stack. pollJoin
  // advances any in-flight join; once connected we reboot after a short grace
  // so the phone's /status poll can show success first.
  for (;;) {
    dns.processNextRequest();
    server.handleClient();
    pollJoin();
    if (joinState == Join::Connected && millis() - connectedAt > 2500) {
      Serial.println("[portal] rebooting into station mode");
      delay(150);
      ESP.restart();
    }
    delay(2);
  }
}

}  // namespace portal
