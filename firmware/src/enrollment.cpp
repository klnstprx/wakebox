#include "enrollment.h"

#include <ArduinoJson.h>
#include <HTTPClient.h>
#include <esp_system.h>
#include <mbedtls/base64.h>

namespace enrollment {

static String base64URL(const uint8_t* bytes, size_t len) {
  unsigned char encoded[64];
  size_t written = 0;
  if (mbedtls_base64_encode(encoded, sizeof(encoded), &written, bytes, len) != 0) return "";
  String out;
  for (size_t i = 0; i < written; ++i) {
    char c = (char)encoded[i];
    if (c == '=') break;
    if (c == '+') c = '-'; else if (c == '/') c = '_';
    out += c;
  }
  return out;
}

String randomSecret() {
  uint8_t bytes[32];
  esp_fill_random(bytes, sizeof(bytes));
  return base64URL(bytes, sizeof(bytes));
}

String randomDeviceId() {
  uint8_t bytes[8];
  esp_fill_random(bytes, sizeof(bytes));
  static const char HEX_DIGITS[] = "0123456789abcdef";
  String out = "WB-";
  for (uint8_t b : bytes) { out += HEX_DIGITS[b >> 4]; out += HEX_DIGITS[b & 15]; }
  return out;
}

static bool decodeURLBase64(String encoded, String& decoded) {
  encoded.replace('-', '+'); encoded.replace('_', '/');
  while (encoded.length() % 4) encoded += '=';
  unsigned char bytes[512]; size_t written = 0;
  int rc = mbedtls_base64_decode(bytes, sizeof(bytes) - 1, &written,
      (const unsigned char*)encoded.c_str(), encoded.length());
  if (rc != 0) return false;
  bytes[written] = 0; decoded = String((const char*)bytes); return true;
}

bool parseSetupCode(const String& rawInput, SetupCode& out) {
  String raw = rawInput; raw.trim();
  if (!raw.startsWith("WB1.")) return false;
  String json;
  if (!decodeURLBase64(raw.substring(4), json)) return false;
  StaticJsonDocument<768> doc;
  if (deserializeJson(doc, json)) return false;
  if (doc["version"].as<int>() != 1) return false;
  out.enrollmentId = doc["enrollment_id"].as<String>();
  out.setupSecret = doc["setup_secret"].as<String>();
  out.relayOrigin = doc["relay_origin"].as<String>();
  out.purpose = doc["purpose"].as<String>();
  if (out.enrollmentId.length() < 8 || out.setupSecret.length() != 43) return false;
  if (!out.relayOrigin.startsWith("https://") || out.relayOrigin.indexOf('/', 8) != -1) return false;
  return out.purpose == "register" || out.purpose == "recover";
}

prefs::PendingEnrollment proposed(const SetupCode& code) {
  prefs::PendingEnrollment p;
  p.enrollmentId = code.enrollmentId; p.setupSecret = code.setupSecret;
  p.purpose = code.purpose; p.relayOrigin = code.relayOrigin;
  p.pollingToken = randomSecret();
  if (code.purpose == "recover") {
    p.deviceId = prefs::deviceId(); p.recoverySecret = prefs::recoverySecret();
  } else {
    p.deviceId = randomDeviceId(); p.recoverySecret = randomSecret();
  }
  return p;
}

int redeemPending(WiFiClientSecure& client) {
  prefs::PendingEnrollment p = prefs::pendingEnrollment();
  if (p.enrollmentId.isEmpty()) return -1;
  StaticJsonDocument<512> request;
  request["purpose"] = p.purpose; request["device_id"] = p.deviceId;
  request["polling_token"] = p.pollingToken; request["recovery_secret"] = p.recoverySecret;
  String body; serializeJson(request, body);
  HTTPClient http;
  http.begin(client, p.relayOrigin + "/v1/enrollments/" + p.enrollmentId + "/redeem");
  http.addHeader("Content-Type", "application/json");
  http.addHeader("Authorization", "Bearer " + p.setupSecret);
  int status = http.POST((uint8_t*)body.c_str(), body.length());
  if (status == 200) {
    StaticJsonDocument<384> response;
    if (deserializeJson(response, http.getString()) || response["status"] != "completed") status = -1;
    else if (!prefs::completePendingEnrollment(response["device_id"].as<String>())) status = -1;
  }
  http.end();
  return status;
}

}  // namespace enrollment
