#include "pair.h"

#include <ArduinoJson.h>
#include <HTTPClient.h>

#include "mbedtls/base64.h"
#include "mbedtls/md.h"
#include "prefs.h"

namespace pair {

// Computes HMAC-SHA256(secret, msg) and writes it base64url-without-padding
// (43 chars + NUL) into out. The key is the RAW ASCII bytes of the 43-char
// base64url factory_secret string — the relay keys its HMAC the same way, never
// base64-decoding the secret first. Returns false on any mbedtls failure.
static bool hmacB64Url(const String& secret, const char* msg, size_t msgLen,
                       char out[44]) {
  unsigned char mac[32];
  const mbedtls_md_info_t* info = mbedtls_md_info_from_type(MBEDTLS_MD_SHA256);
  if (info == nullptr) {
    return false;
  }
  int rc = mbedtls_md_hmac(info, (const unsigned char*)secret.c_str(),
                           secret.length(), (const unsigned char*)msg, msgLen,
                           mac);
  if (rc != 0) {
    return false;
  }

  // 32 raw bytes -> 44 base64 chars + NUL; mbedtls errors if dst is smaller.
  unsigned char b64[45];
  size_t olen = 0;
  rc = mbedtls_base64_encode(b64, sizeof b64, &olen, mac, sizeof mac);
  if (rc != 0) {
    return false;
  }

  // Standard -> URL alphabet; stop at the first '=' (raw, unpadded form).
  size_t n = 0;
  for (size_t i = 0; i < olen && n < 43; i++) {
    char c = (char)b64[i];
    if (c == '=') {
      break;
    }
    if (c == '+') {
      c = '-';
    } else if (c == '/') {
      c = '_';
    }
    out[n++] = c;
  }
  out[n] = '\0';  // n == 43 in the success path
  return true;
}

// One pairing attempt. Returns the HTTPClient status code (negative on
// transport error), or stores the token and returns 200 on success.
static int pairAttempt(WiFiClientSecure& client, const String& pairUrl,
                       const String& deviceId, const String& factorySecret) {
  // time_t is 32-bit on this core; always widen through (long long) for printf.
  int64_t ts = (int64_t)time(nullptr);

  // Canonical message signed by both ends: "v1\n" + device_id + "\n" + decimal ts.
  char msg[64];
  snprintf(msg, sizeof msg, "v1\n%s\n%lld", deviceId.c_str(), (long long)ts);

  char hmac[44];
  if (!hmacB64Url(factorySecret, msg, strlen(msg), hmac)) {
    Serial.println("[pair] hmac compute failed");
    return -1;
  }

  // Hand-built JSON, NOT ArduinoJson: avoids the int64 serialization-config
  // question, and every field is hex/base64url/decimal so no value can contain
  // a character that needs JSON escaping — escaping is provably unneeded here.
  char body[160];
  snprintf(body, sizeof body,
           "{\"device_id\":\"%s\",\"ts\":%lld,\"hmac\":\"%s\"}",
           deviceId.c_str(), (long long)ts, hmac);

  HTTPClient http;
  http.begin(client, pairUrl);
  http.addHeader("Content-Type", "application/json");
  int code = http.POST((uint8_t*)body, strlen(body));

  if (code == 200) {
    String resp = http.getString();
    StaticJsonDocument<256> doc;
    DeserializationError err = deserializeJson(doc, resp);
    if (err) {
      Serial.printf("[pair] 200 but json error: %s\n", err.c_str());
      http.end();
      return -1;  // treat as transient so we back off and retry
    }
    const char* token = doc["device_token"];
    if (token == nullptr || *token == '\0') {
      Serial.println("[pair] 200 but empty device_token");
      http.end();
      return -1;
    }
    prefs::setDeviceToken(token);  // NEVER log the token or the hmac
    Serial.println("[pair] paired");
  }

  http.end();
  return code;
}

void ensurePaired(WiFiClientSecure& client, const String& relayUrl,
                  const String& deviceId, const String& factorySecret) {
  const String pairUrl = relayUrl + "/v1/devices/pair";

  int authFails = 0;
  uint32_t backoffMs = 1000;

  for (;;) {
    int code = pairAttempt(client, pairUrl, deviceId, factorySecret);

    if (code == 200 && !prefs::deviceToken().isEmpty()) {
      return;
    }

    if (code == 401 || code == 409) {
      // Auth/replay rejection. These prove connectivity, so reset the
      // transient backoff. Five in a row means our stored identity is no
      // longer accepted by the relay — wipe user state and reboot.
      Serial.printf("[pair] rejected http %d\n", code);
      backoffMs = 1000;
      if (++authFails >= 5) {
        Serial.println("[pair] 5 consecutive rejections — clearing user state");
        prefs::clearUserState();
        ESP.restart();
      }
      delay(60000);
      continue;
    }

    // Transport error (negative), 5xx, 429, or any other code: back off and
    // retry forever. Pairing cannot proceed without the relay.
    Serial.printf("[pair] transient http %d, backing off %lu ms\n", code,
                  (unsigned long)backoffMs);
    delay(backoffMs);
    backoffMs = min(backoffMs * 2, (uint32_t)300000);
  }
}

}  // namespace pair
