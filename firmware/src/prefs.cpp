#include "prefs.h"

#include <Preferences.h>

namespace prefs {

static Preferences nvs;
static const uint8_t ACTIVE_VERSION = 1;
static const uint8_t PENDING_VERSION = 1;

void begin() {
  if (!nvs.begin("wakebox", false)) {
    Serial.println("[prefs] failed to open NVS");
  }
}

String wifiSsid() { return nvs.getString("wifi_ssid", ""); }
String wifiPass() { return nvs.getString("wifi_pass", ""); }
bool wifiOk() { return nvs.getBool("wifi_ok", false); }
void setWifi(const String& ssid, const String& pass) {
  nvs.putString("wifi_ssid", ssid);
  nvs.putString("wifi_pass", pass);
  nvs.remove("wifi_ok");
}
void setWifiOk() { nvs.putBool("wifi_ok", true); }
void clearWifi() {
  nvs.remove("wifi_ssid");
  nvs.remove("wifi_pass");
  nvs.remove("wifi_ok");
}

bool enrolled() { return nvs.getUChar("active_v", 0) == ACTIVE_VERSION; }
String deviceId() {
  String active = nvs.getString("device_id", "");
  if (!active.isEmpty()) return active;
  return nvs.getString("p_device", "");
}
String deviceToken() { return nvs.getString("device_token", ""); }
String recoverySecret() {
  String active = nvs.getString("recovery", "");
  if (!active.isEmpty()) return active;
  return nvs.getString("p_recovery", "");
}
String relayUrl() {
  String active = nvs.getString("relay_url", "");
  if (!active.isEmpty()) return active;
  return nvs.getString("p_relay", "");
}

bool hasPendingEnrollment() { return nvs.getUChar("pending_v", 0) == PENDING_VERSION; }

PendingEnrollment pendingEnrollment() {
  PendingEnrollment p;
  if (!hasPendingEnrollment()) return p;
  p.enrollmentId = nvs.getString("p_enroll", "");
  p.setupSecret = nvs.getString("p_setup", "");
  p.purpose = nvs.getString("p_purpose", "");
  p.deviceId = nvs.getString("p_device", "");
  p.pollingToken = nvs.getString("p_poll", "");
  p.recoverySecret = nvs.getString("p_recovery", "");
  p.relayOrigin = nvs.getString("p_relay", "");
  return p;
}

static void writePending(const PendingEnrollment& p) {
  nvs.putString("p_enroll", p.enrollmentId);
  nvs.putString("p_setup", p.setupSecret);
  nvs.putString("p_purpose", p.purpose);
  nvs.putString("p_device", p.deviceId);
  nvs.putString("p_poll", p.pollingToken);
  nvs.putString("p_recovery", p.recoverySecret);
  nvs.putString("p_relay", p.relayOrigin);
  // Version is the commit marker and is always written last.
  nvs.putUChar("pending_v", PENDING_VERSION);
}

void savePendingEnrollment(const PendingEnrollment& p) { writePending(p); }
void replacePendingForRecovery(const PendingEnrollment& p) {
  nvs.remove("pending_v");
  writePending(p);
}

static void clearPending() {
  nvs.remove("pending_v");
  nvs.remove("p_enroll"); nvs.remove("p_setup"); nvs.remove("p_purpose");
  nvs.remove("p_device"); nvs.remove("p_poll"); nvs.remove("p_recovery"); nvs.remove("p_relay");
}

bool completePendingEnrollment(const String& returnedDeviceId) {
  PendingEnrollment p = pendingEnrollment();
  if (p.deviceId.isEmpty() || p.deviceId != returnedDeviceId) return false;
  nvs.putString("device_id", p.deviceId);
  nvs.putString("device_token", p.pollingToken);
  nvs.putString("recovery", p.recoverySecret);
  nvs.putString("relay_url", p.relayOrigin);
  // The active version is the durable commit marker. Only then remove pending.
  nvs.putUChar("active_v", ACTIVE_VERSION);
  clearPending();
  clearSetupRequest();
  return true;
}

bool setupRequested() { return nvs.getBool("setup_req", false); }
void requestSetup() { nvs.putBool("setup_req", true); }
void clearSetupRequest() { nvs.remove("setup_req"); }
bool setupSeen() { return nvs.getBool("setup_seen", false); }
void markSetupSeen() { nvs.putBool("setup_seen", true); }

}  // namespace prefs
