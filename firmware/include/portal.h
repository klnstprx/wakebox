#pragma once

#include <Arduino.h>

namespace portal {

String apSsid(const String& deviceId);     // "WakeBox-" + suffix after "WB-"
[[noreturn]] void run(const String& ssid);  // softAP + DNS hijack + captive portal; exits only via ESP.restart()

}  // namespace portal
