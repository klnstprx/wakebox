#include "led.h"

#include <Arduino.h>

static const uint8_t LED_PIN = 2;

// LED state machine driven by ledTask on core 0 — runs independently of
// loop() blocking on the relay long-poll.
static volatile LedMode ledMode = LedMode::Connecting;
static volatile unsigned long ledModeStart = 0;

void setLedMode(LedMode m) {
  ledMode = m;
  ledModeStart = millis();
}

static void setLedOutput(bool on) {
#if defined(CONFIG_IDF_TARGET_ESP32S3) && defined(RGB_BUILTIN)
  neopixelWrite(RGB_BUILTIN, 0, 0, on ? 16 : 0);
#else
  digitalWrite(LED_PIN, on ? HIGH : LOW);
#endif
}

static void ledTask(void *) {
#if !(defined(CONFIG_IDF_TARGET_ESP32S3) && defined(RGB_BUILTIN))
  pinMode(LED_PIN, OUTPUT);
#endif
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
      case LedMode::ApMode:  // setup mode: slow blink 1 Hz (DESIGN.md LED table)
        on = (now / 500) % 2 == 0;
        break;
      case LedMode::CredsBad: {  // wrong wifi password: rapid + 2s pause loop (transient, ~3s before reboot)
        unsigned long t = now % 3000;
        on = t < 1000 && (t / 100) % 2 == 0;
        break;
      }
      case LedMode::Fatal: {  // not factory-flashed: 3 fast flashes + 1s pause
        unsigned long t = now % 1600;
        on = t < 600 && (t / 100) % 2 == 0;
        break;
      }
    }
    setLedOutput(on);
    vTaskDelay(pdMS_TO_TICKS(20));
  }
}

void startLedTask() {
  // Pin LED driver to core 0; Arduino loop() runs on core 1 by default.
  xTaskCreatePinnedToCore(ledTask, "led", 2048, nullptr, 1, nullptr, 0);
}
