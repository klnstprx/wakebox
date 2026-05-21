#include <Arduino.h>
#include <ArduinoJson.h>
#include <HTTPClient.h>
#include <WakeOnLan.h>
#include <WiFi.h>
#include <WiFiClientSecure.h>
#include <WiFiUdp.h>

#include "secrets.h"

// ISRG Root X1 — the Let's Encrypt root that signs (via E5/E6/E8/E…
// intermediates) Cloudflare's free-plan edge certificate for wakebox.tech.
// Valid until 2035-06-04. Replace if Cloudflare ever migrates off LE.
static const char ROOT_CA_PEM[] PROGMEM = R"PEM(-----BEGIN CERTIFICATE-----
MIIFazCCA1OgAwIBAgIRAIIQz7DSQONZRGPgu2OCiwAwDQYJKoZIhvcNAQELBQAw
TzELMAkGA1UEBhMCVVMxKTAnBgNVBAoTIEludGVybmV0IFNlY3VyaXR5IFJlc2Vh
cmNoIEdyb3VwMRUwEwYDVQQDEwxJU1JHIFJvb3QgWDEwHhcNMTUwNjA0MTEwNDM4
WhcNMzUwNjA0MTEwNDM4WjBPMQswCQYDVQQGEwJVUzEpMCcGA1UEChMgSW50ZXJu
ZXQgU2VjdXJpdHkgUmVzZWFyY2ggR3JvdXAxFTATBgNVBAMTDElTUkcgUm9vdCBY
MTCCAiIwDQYJKoZIhvcNAQEBBQADggIPADCCAgoCggIBAK3oJHP0FDfzm54rVygc
h77ct984kIxuPOZXoHj3dcKi/vVqbvYATyjb3miGbESTtrFj/RQSa78f0uoxmyF+
0TM8ukj13Xnfs7j/EvEhmkvBioZxaUpmZmyPfjxwv60pIgbz5MDmgK7iS4+3mX6U
A5/TR5d8mUgjU+g4rk8Kb4Mu0UlXjIB0ttov0DiNewNwIRt18jA8+o+u3dpjq+sW
T8KOEUt+zwvo/7V3LvSye0rgTBIlDHCNAymg4VMk7BPZ7hm/ELNKjD+Jo2FR3qyH
B5T0Y3HsLuJvW5iB4YlcNHlsdu87kGJ55tukmi8mxdAQ4Q7e2RCOFvu396j3x+UC
B5iPNgiV5+I3lg02dZ77DnKxHZu8A/lJBdiB3QW0KtZB6awBdpUKD9jf1b0SHzUv
KBds0pjBqAlkd25HN7rOrFleaJ1/ctaJxQZBKT5ZPt0m9STJEadao0xAH0ahmbWn
OlFuhjuefXKnEgV4We0+UXgVCwOPjdAvBbI+e0ocS3MFEvzG6uBQE3xDk3SzynTn
jh8BCNAw1FtxNrQHusEwMFxIt4I7mKZ9YIqioymCzLq9gwQbooMDQaHWBfEbwrbw
qHyGO0aoSCqI3Haadr8faqU9GY/rOPNk3sgrDQoo//fb4hVC1CLQJ13hef4Y53CI
rU7m2Ys6xt0nUW7/vGT1M0NPAgMBAAGjQjBAMA4GA1UdDwEB/wQEAwIBBjAPBgNV
HRMBAf8EBTADAQH/MB0GA1UdDgQWBBR5tFnme7bl5AFzgAiIyBpY9umbbjANBgkq
hkiG9w0BAQsFAAOCAgEAVR9YqbyyqFDQDLHYGmkgJykIrGF1XIpu+ILlaS/V9lZL
ubhzEFnTIZd+50xx+7LSYK05qAvqFyFWhfFQDlnrzuBZ6brJFe+GnY+EgPbk6ZGQ
3BebYhtF8GaV0nxvwuo77x/Py9auJ/GpsMiu/X1+mvoiBOv/2X/qkSsisRcOj/KK
NFtY2PwByVS5uCbMiogziUwthDyC3+6WVwW6LLv3xLfHTjuCvjHIInNzktHCgKQ5
ORAzI4JMPJ+GslWYHb4phowim57iaztXOoJwTdwJx4nLCgdNbOhdjsnvzqvHu7Ur
TkXWStAmzOVyyghqpZXjFaH3pO3JLF+l+/+sKAIuvtd7u+Nxe5AW0wdeRlN8NwdC
jNPElpzVmbUq4JUagEiuTDkHzsxHpFKVK7q4+63SM1N95R1NbdWhscdCb+ZAJzVc
oyi3B43njTOQ5yOf+1CceWxG1bQVs5ZufpsMljq4Ui0/1lvh+wjChP4kqKOJ2qxq
4RgqsahDYVvTH9w7jXbyLeiNdd8XM2w9U/t7y0Ff/9yi0GE44Za4rF2LN9d11TPA
mRGunUHBcnWEvgJBQl9nJEiU0Zsnvgc/ubhPgXRR4Xq37Z0j4r7g1SgEEzwxA57d
emyPxgcYxn/eR44/KJ4EBs+lVDR3veyJm+kXQ99b21/+jh5Xos1AnX5iItreGCc=
-----END CERTIFICATE-----
)PEM";

static WiFiClientSecure secureClient;

static WiFiUDP udp;
static WakeOnLan WOL(udp);

static const uint8_t LED_PIN = 2;

// LED state machine driven by ledTask on core 0 — runs independently of
// loop() blocking on the relay long-poll.
enum class LedMode { Connecting, Idle, WakeBurst };
static volatile LedMode ledMode = LedMode::Connecting;
static volatile unsigned long ledModeStart = 0;

static void setLedMode(LedMode m) {
  ledMode = m;
  ledModeStart = millis();
}

static void ledTask(void *) {
  pinMode(LED_PIN, OUTPUT);
  for (;;) {
    unsigned long now = millis();
    bool on = false;
    switch (ledMode) {
      case LedMode::Connecting:
        on = (now / 100) % 2 == 0;
        break;
      case LedMode::Idle:
        // Free-running heartbeat: 100ms flash every 2s.
        on = (now % 2000) < 100;
        break;
      case LedMode::WakeBurst: {
        unsigned long t = now - ledModeStart;
        if (t < 600) {
          on = (t / 100) % 2 == 0;
        } else {
          setLedMode(LedMode::Idle);
        }
        break;
      }
    }
    digitalWrite(LED_PIN, on ? HIGH : LOW);
    vTaskDelay(pdMS_TO_TICKS(20));
  }
}

static void connectWifi() {
  setLedMode(LedMode::Connecting);
  Serial.printf("[wifi] connecting to %s", WIFI_SSID);
  WiFi.mode(WIFI_STA);
  WiFi.begin(WIFI_SSID, WIFI_PASSWORD);

  unsigned long start = millis();
  unsigned long lastDot = 0;
  while (WiFi.status() != WL_CONNECTED) {
    if (millis() - start > 30000) {
      Serial.println("\n[wifi] timeout, restarting");
      ESP.restart();
    }
    if (millis() - lastDot > 500) {
      Serial.print(".");
      lastDot = millis();
    }
    delay(20);
  }
  Serial.printf("\n[wifi] connected, ip=%s rssi=%d\n",
                WiFi.localIP().toString().c_str(), WiFi.RSSI());

  WOL.calculateBroadcastAddress(WiFi.localIP(), WiFi.subnetMask());
  setLedMode(LedMode::Idle);
}

// WiFiClientSecure validates the server cert's notBefore/notAfter against
// the system clock. ESP32 boots at epoch 1970, so we must sync NTP before
// the first TLS handshake or every poll will fail with "cert not yet valid".
static void syncTime() {
  configTime(0, 0, "pool.ntp.org", "time.cloudflare.com");
  Serial.print("[time] syncing");
  unsigned long start = millis();
  time_t now = time(nullptr);
  while (now < 1700000000) { // 2023-11-14; anything earlier is clearly unsynced
    if (millis() - start > 15000) {
      Serial.println("\n[time] sync timeout, continuing — TLS may fail until NTP catches up");
      return;
    }
    delay(200);
    Serial.print(".");
    now = time(nullptr);
  }
  Serial.printf("\n[time] synced: epoch=%lld\n", (long long)now);
}

static void sendMagicPacketTo(const char *mac) {
  setLedMode(LedMode::WakeBurst);
  for (int i = 0; i < 3; i++) {
    WOL.sendMagicPacket(mac);
    delay(100);
  }
}

// Built once at startup so the long-poll loop doesn't churn the Arduino String
// heap (~3.5k allocations/day at the default 25s cadence otherwise).
static const String pollURL    = String(RELAY_URL) + "/v1/poll";
static const String authHeader = String("Bearer ") + DEVICE_TOKEN;

static void pollRelay() {
  HTTPClient http;
  http.begin(secureClient, pollURL);
  http.setTimeout(30000); // > relay's 25s pollTimeout
  http.addHeader("Authorization", authHeader);

  int code = http.GET();
  if (code == 200) {
    String body = http.getString();
    StaticJsonDocument<256> doc;
    DeserializationError err = deserializeJson(doc, body);
    if (err) {
      Serial.printf("[relay] json error: %s\n", err.c_str());
    } else {
      const char *target = doc["target"];
      if (target && *target) {
        Serial.printf("[wake] %s\n", target);
        sendMagicPacketTo(target);
      } else {
        Serial.println("[relay] 200 but no target field");
      }
    }
  } else if (code == 204) {
    // no command, loop immediately
  } else {
    Serial.printf("[relay] http %d, backing off 1s\n", code);
    delay(1000);
  }
  http.end();
}

void setup() {
  Serial.begin(115200);
  delay(200);
  Serial.println("\n[boot] wakebox");

  // Pin LED driver to core 0; Arduino loop() runs on core 1 by default.
  xTaskCreatePinnedToCore(ledTask, "led", 2048, nullptr, 1, nullptr, 0);

  connectWifi();
  syncTime();

  // Cert pinning: validate the relay's TLS chain against ISRG Root X1
  // before sending the bearer token. Set once; the same client is reused
  // for every poll so we don't pay the PEM-parse cost per request.
  secureClient.setCACert(ROOT_CA_PEM);
}

void loop() {
  if (WiFi.status() != WL_CONNECTED) {
    Serial.println("[wifi] disconnected, reconnecting");
    connectWifi();
  }
  pollRelay();
}
