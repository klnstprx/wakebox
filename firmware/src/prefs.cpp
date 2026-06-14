#include "prefs.h"

#include <Preferences.h>

#include "secrets.h"  // RELAY_URL only

#ifndef DEVICE_ID
#define DEVICE_ID ""
#endif
#ifndef FACTORY_SECRET
#define FACTORY_SECRET ""
#endif
#ifndef WIFI_SSID_SEED
#define WIFI_SSID_SEED ""
#endif
#ifndef WIFI_PASS_SEED
#define WIFI_PASS_SEED ""
#endif

namespace prefs {

// One NVS handle opened read-write in begin() and kept open for the device
// lifetime. NVS is internally thread-safe, so clearUserState() may run from a
// task other than the one that opened it.
static Preferences nvs;

// All keys ≤15 chars — the NVS key-name limit.
static const char* KEY_DEVICE_ID = "device_id";
static const char* KEY_FACTORY = "factory_secret";
static const char* KEY_WIFI_SSID = "wifi_ssid";
static const char* KEY_WIFI_PASS = "wifi_pass";
static const char* KEY_WIFI_OK = "wifi_ok";
static const char* KEY_TOKEN = "device_token";
static const char* KEY_RELAY_URL = "relay_url";

// Write value only when it is non-empty AND the key is currently absent.
// Never logs the value: factory_secret and wifi_pass are secrets.
static void seedIfAbsent(const char* key, const char* value) {
  if (value == nullptr || value[0] == '\0') {
    return;
  }
  if (nvs.isKey(key)) {
    return;
  }
  nvs.putString(key, value);
  Serial.printf("[prefs] seeded %s from build flags\n", key);
}

void begin() {
  if (!nvs.begin("wakebox", false)) {
    Serial.println("[prefs] FAILED to open NVS namespace 'wakebox' — getters will return defaults");
  }

  seedIfAbsent(KEY_DEVICE_ID, DEVICE_ID);
  seedIfAbsent(KEY_FACTORY, FACTORY_SECRET);
  seedIfAbsent(KEY_RELAY_URL, RELAY_URL);

  // Dev-convenience Wi-Fi seeds: only seed the password when an SSID seed is
  // present (an empty SSID seed means "no preconfigured network").
  seedIfAbsent(KEY_WIFI_SSID, WIFI_SSID_SEED);
  if (WIFI_SSID_SEED[0] != '\0') {
    seedIfAbsent(KEY_WIFI_PASS, WIFI_PASS_SEED);
  }
}

String deviceId() { return nvs.getString(KEY_DEVICE_ID, ""); }
String factorySecret() { return nvs.getString(KEY_FACTORY, ""); }
String wifiSsid() { return nvs.getString(KEY_WIFI_SSID, ""); }
String wifiPass() { return nvs.getString(KEY_WIFI_PASS, ""); }
String deviceToken() { return nvs.getString(KEY_TOKEN, ""); }
String relayUrl() { return nvs.getString(KEY_RELAY_URL, ""); }
bool wifiOk() { return nvs.getBool(KEY_WIFI_OK, false); }

void setWifi(const String& ssid, const String& pass) {
  nvs.putString(KEY_WIFI_SSID, ssid);
  nvs.putString(KEY_WIFI_PASS, pass);
}

void setWifiOk() { nvs.putBool(KEY_WIFI_OK, true); }

void setDeviceToken(const String& token) { nvs.putString(KEY_TOKEN, token); }

void clearWifi() {
  nvs.remove(KEY_WIFI_SSID);
  nvs.remove(KEY_WIFI_PASS);
  nvs.remove(KEY_WIFI_OK);
}

void clearUserState() {
  // NEVER call Preferences::clear() — that wipes the whole namespace including
  // device_id/factory_secret/relay_url, which must survive every reset path.
  clearWifi();
  nvs.remove(KEY_TOKEN);
}

}  // namespace prefs
