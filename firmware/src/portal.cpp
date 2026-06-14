#include "portal.h"

#include <DNSServer.h>
#include <WebServer.h>
#include <WiFi.h>

#include "led.h"
#include "prefs.h"

namespace portal {

// Setup form. %s is replaced once at run() entry with the device ID. No JS, no
// external assets. NEVER echo user input back into this page.
static const char FORM_PAGE[] PROGMEM =
    "<!DOCTYPE html><html><head><meta charset=utf-8>"
    "<meta name=viewport content=\"width=device-width,initial-scale=1\">"
    "<title>WakeBox setup</title>"
    "<style>body{font-family:sans-serif;margin:2em;max-width:24em}"
    // %% — this is an snprintf format string; a literal percent must be doubled.
    "input{display:block;width:100%%;margin:.4em 0;padding:.5em;box-sizing:border-box}"
    "button{padding:.6em 1.2em}.n{color:#666;font-size:.85em}.e{color:#c00}</style>"
    "</head><body><h2>WakeBox setup</h2>"
    "<p class=n>Device %s</p>"
    "%s"  // error line slot (empty or the <p class=e>...</p> block)
    "<form method=POST action=/save>"
    "<label>Wi-Fi network<input name=ssid maxlength=32></label>"
    "<label>Password<input type=password name=password maxlength=63></label>"
    "<button type=submit>Save</button></form>"
    "<p class=n>2.4 GHz networks only.</p>"
    "</body></html>";

static const char ERR_LINE[] PROGMEM =
    "<p class=e>Enter a Wi-Fi network name.</p>";

static const char SAVED_PAGE[] PROGMEM =
    "<!DOCTYPE html><html><head><meta charset=utf-8>"
    "<meta name=viewport content=\"width=device-width,initial-scale=1\">"
    "<title>WakeBox setup</title>"
    "<style>body{font-family:sans-serif;margin:2em;max-width:24em}</style>"
    "</head><body><h2>Connecting</h2>"
    "<p>Connecting to your Wi-Fi &mdash; if the light returns to slow blinking, "
    "the password was wrong; reconnect to this network and try again.</p>"
    "</body></html>";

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
  // the initial render; handleSave() rebuilds with ERR_LINE on bad input.
  char buf[sizeof(FORM_PAGE) + DEVICE_ID_HEADROOM];
  snprintf(buf, sizeof(buf), FORM_PAGE, prefs::deviceId().c_str(), "");
  formPage = buf;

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
