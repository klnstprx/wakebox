#include <Arduino.h>
#include <ArduinoJson.h>
#include <HTTPClient.h>
#include <WakeOnLan.h>
#include <WiFi.h>
#include <WiFiClientSecure.h>
#include <WiFiUdp.h>

#include "led.h"
#include "pair.h"
#include "portal.h"
#include "prefs.h"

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

// Built once at the end of setup() so the long-poll loop doesn't churn the
// Arduino String heap (~3.5k allocations/day at the default 25s cadence
// otherwise). File-scope but NOT initialized at static-init time: NVS is
// unreadable before prefs::begin(), so these are assigned from prefs once
// setup() has the relay URL and minted token in hand.
static String pollURL;
static String authHeader;

// device_id and factory_secret are burned at the factory via `pio run -e
// factory`. A unit that boots without them was never provisioned and cannot
// ever pair — there is nothing to retry, so we wedge here forever with the
// Fatal LED pattern rather than spin pointlessly in the pairing loop.
[[noreturn]] static void fatalUnprovisioned() {
  setLedMode(LedMode::Fatal);
  for (;;) {
    Serial.println("[boot] FATAL: device_id/factory_secret missing — unit was not factory-flashed");
    Serial.println("[boot] run `relay provision-device` and flash with the printed env … pio run -e factory command");
    delay(5000);
  }
}

static void resetButtonTask(void *) {
  pinMode(0, INPUT_PULLUP);  // GPIO0 = BOOT button
  uint32_t heldMs = 0;
  for (;;) {
    heldMs = (digitalRead(0) == LOW) ? heldMs + 100 : 0;
    if (heldMs >= 10000) {
      Serial.println("[reset] BOOT held 10s — wiping wifi + device_token, keeping identity");
      prefs::clearUserState();
      setLedMode(LedMode::ApMode);
      // GPIO0 LOW during reset straps the chip into the ROM serial bootloader —
      // wait for release before restarting or the device hangs in download mode.
      while (digitalRead(0) == LOW) vTaskDelay(pdMS_TO_TICKS(50));
      ESP.restart();
    }
    vTaskDelay(pdMS_TO_TICKS(100));
  }
}

static void startResetButtonTask() {
  // Stack 4096: clearUserState() reaches into NVS, which is stack-hungry.
  xTaskCreatePinnedToCore(resetButtonTask, "reset_btn", 4096, nullptr, 1, nullptr, 0);
}

// WiFiClientSecure validates the server cert's notBefore/notAfter against
// the system clock. ESP32 boots at epoch 1970, so we must sync NTP before
// the first TLS handshake or every poll will fail with "cert not yet valid".
static bool syncTime() {
  // Start SNTP only once: re-calling configTime() restarts the daemon and
  // discards progress already made toward a sync.
  static bool started = false;
  if (!started) {
    configTime(0, 0, "pool.ntp.org", "time.cloudflare.com");
    started = true;
  }
  Serial.print("[time] syncing");
  unsigned long start = millis();
  time_t now = time(nullptr);
  while (now < 1700000000) {  // 2023-11-14; anything earlier is clearly unsynced
    if (millis() - start > 15000) {
      Serial.println("\n[time] sync timeout");
      return false;
    }
    delay(200);
    Serial.print(".");
    now = time(nullptr);
  }
  Serial.printf("\n[time] synced: epoch=%lld\n", (long long)now);
  return true;
}

static void connectWifiOrFailover() {
  setLedMode(LedMode::Connecting);
  String ssid = prefs::wifiSsid();
  Serial.printf("[wifi] connecting to %s", ssid.c_str());
  WiFi.mode(WIFI_STA);
  WiFi.begin(ssid.c_str(), prefs::wifiPass().c_str());

  unsigned long start = millis();
  unsigned long lastDot = 0;
  while (WiFi.status() != WL_CONNECTED) {
    if (millis() - start > 30000) {
      // Power-outage rationale: the ESP32 cold-boots in ~2s but consumer
      // routers take 1–3 min to come back. If the stored creds have worked
      // before, a 30s timeout almost always means the router is still booting
      // — clearing them on every blip would strand the device in setup mode
      // after every power cut. So: proven creds → retry forever; creds that
      // have NEVER worked → assume a bad password and fall back to the portal.
      if (prefs::wifiOk()) {
        Serial.println("\n[wifi] join failed after 30s — creds previously worked, retrying (router may still be booting)");
        ESP.restart();
      }
      Serial.println("\n[wifi] join failed after 30s — creds never worked, clearing and entering setup");
      setLedMode(LedMode::CredsBad);
      delay(3000);
      prefs::clearWifi();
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

  prefs::setWifiOk();  // mark these creds proven before returning
  WOL.calculateBroadcastAddress(WiFi.localIP(), WiFi.subnetMask());
}

static void sendMagicPacketTo(const char *mac) {
  setLedMode(LedMode::WakeBurst);
  for (int i = 0; i < 3; i++) {
    WOL.sendMagicPacket(mac);
    delay(100);
  }
}

static void pollRelay() {
  HTTPClient http;
  http.begin(secureClient, pollURL);
  http.setTimeout(30000);  // > relay's 25s pollTimeout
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

  prefs::begin();
  startLedTask();
  startResetButtonTask();  // active in EVERY mode, incl. portal + fatal

  if (prefs::deviceId().isEmpty() || prefs::factorySecret().isEmpty()) {
    fatalUnprovisioned();  // [[noreturn]]
  }

  if (prefs::wifiSsid().isEmpty()) {
    setLedMode(LedMode::ApMode);
    portal::run(portal::apSsid(prefs::deviceId()));  // [[noreturn]]
  }

  // Connecting (set inside connectWifiOrFailover) is held through NTP +
  // pairing; Idle is only set at the end of setup() so the heartbeat
  // means "actually polling".
  connectWifiOrFailover();

  while (!syncTime()) {
    Serial.println("[time] sync failed, retrying in 30s");
    delay(30000);
  }

  // Set the CA before the first TLS use — which is now pairing, not the poll.
  secureClient.setCACert(ROOT_CA_PEM);

  if (prefs::deviceToken().isEmpty()) {
    pair::ensurePaired(secureClient, prefs::relayUrl(), prefs::deviceId(),
                       prefs::factorySecret());
  }

  pollURL = prefs::relayUrl() + "/v1/poll";
  authHeader = "Bearer " + prefs::deviceToken();

  setLedMode(LedMode::Idle);  // heartbeat now means "actually polling"
}

void loop() {
  if (WiFi.status() != WL_CONNECTED) {
    Serial.println("[wifi] disconnected, reconnecting");
    connectWifiOrFailover();
    setLedMode(LedMode::Idle);  // already paired — straight back to polling
  }
  pollRelay();
}
