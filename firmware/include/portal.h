#pragma once

#include <Arduino.h>

namespace portal {

String apSsid();
void init();
// The serial task owns Serial.read() in every firmware mode. It emits setup
// network credentials and accepts pairing codes only while the protected setup
// AP is active.
void handleSerial();
void setWaiting();
[[noreturn]] void run();

}  // namespace portal
