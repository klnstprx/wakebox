#pragma once

#include <Arduino.h>

namespace portal {

String apSsid();
// The serial task owns Serial.read() in every firmware mode. It emits setup
// network credentials only while the protected setup AP is active.
void handleSerial();
void setWaiting();
[[noreturn]] void run();

}  // namespace portal
