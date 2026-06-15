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
// FORM_PAGE is an snprintf format string, so every literal '%' in it must be
// doubled ('%%'). The shared macros below are deliberately percent-free (the
// card width uses vw math, not '%'), so they're safe to drop into a format
// string and a plain page alike.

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

static const char SAVED_PAGE[] PROGMEM =
    PORTAL_HEAD
    "p{margin:0;color:var(--dm)}"
    "</style></head><body>"
    "<div class=card>"
    "<div class=brand>" BRAND_SVG "<b>WakeBox</b></div>"
    "<h2>Connecting&hellip;</h2>"
    "<p>WakeBox is joining your Wi-Fi. If the light goes back to a slow blink, "
    "the password didn't work &mdash; reconnect to this network and try again.</p>"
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

static void sendRedirect() {
  // Absolute URL: the requested Host is a hijacked public domain, so a relative
  // Location would resolve against that domain, not the AP.
  server.sendHeader("Location", "http://192.168.4.1/", true);
  server.send(302, "text/plain", "");
}

static void handleRoot() {
  server.send(200, "text/html", formPage);
}

static void handleSave() {
  String ssid = server.arg("ssid");
  String pass = server.arg("password");
  if (ssid.length() == 0) {
    // Re-send the form with a visible error line. Never echo user input.
    char buf[sizeof(FORM_PAGE) + sizeof(ERR_LINE) + DEVICE_ID_HEADROOM];
    snprintf(buf, sizeof(buf), FORM_PAGE, prefs::deviceId().c_str(), ERR_LINE);
    server.send(200, "text/html", buf);
    return;
  }
  prefs::setWifi(ssid, pass);
  server.send(200, "text/html", SAVED_PAGE);
  // Immediate restart truncates the TCP flush of the page above; give the
  // client time to receive it before rebooting into STA mode.
  delay(1500);
  ESP.restart();
}

static void handleApple() {
  server.send(200, "text/html", APPLE_PAGE);
}

void run(const String& ssid) {
  setLedMode(LedMode::ApMode);

  // Build the form page once (one-shot allocation). The error slot is empty on
  // the initial render; handleSave() rebuilds with ERR_LINE on bad input. Scoped
  // so the ~2 KB stack buffer is freed before the forever poll loop — formPage
  // keeps the rendered HTML on the heap.
  {
    char buf[sizeof(FORM_PAGE) + DEVICE_ID_HEADROOM];
    snprintf(buf, sizeof(buf), FORM_PAGE, prefs::deviceId().c_str(), "");
    formPage = buf;
  }

  WiFi.mode(WIFI_AP);
  // Open network, default config — AP IP is 192.168.4.1 (no softAPConfig).
  bool ok = WiFi.softAP(ssid.c_str());
  Serial.printf("[portal] softAP '%s' %s, ip=%s\n", ssid.c_str(),
                ok ? "up" : "FAILED", WiFi.softAPIP().toString().c_str());

  dns.start(53, "*", WiFi.softAPIP());  // wildcard hijack: every name -> AP IP

  server.on("/", HTTP_GET, handleRoot);
  server.on("/save", HTTP_POST, handleSave);
  server.on("/hotspot-detect.html", HTTP_GET, handleApple);  // iOS/macOS
  server.on("/generate_204", HTTP_GET, sendRedirect);        // Android
  server.on("/connecttest.txt", HTTP_GET, sendRedirect);     // Windows
  server.on("/ncsi.txt", HTTP_GET, sendRedirect);            // Windows
  server.on("/canonical.html", HTTP_GET, sendRedirect);      // Mozilla
  server.onNotFound(sendRedirect);
  server.begin();

  // Both servers are poll-driven; the delay yields to the Wi-Fi stack.
  for (;;) {
    dns.processNextRequest();
    server.handleClient();
    delay(2);
  }
}

}  // namespace portal
