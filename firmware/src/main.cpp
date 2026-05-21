#include <Arduino.h>
#include <ArduinoJson.h>
#include <HTTPClient.h>
#include <WakeOnLan.h>
#include <WiFi.h>
#include <WiFiUdp.h>

#include "secrets.h"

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
  http.begin(pollURL);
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
}

void loop() {
  if (WiFi.status() != WL_CONNECTED) {
    Serial.println("[wifi] disconnected, reconnecting");
    connectWifi();
  }
  pollRelay();
}
