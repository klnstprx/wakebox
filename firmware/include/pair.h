#pragma once

#include <Arduino.h>
#include <WiFiClientSecure.h>

namespace pair {

// Blocks until a device_token is stored in NVS, then returns. On 5 consecutive
// 401/409 responses it clears user NVS state and restarts (never returns).
// Transient failures (5xx, network, 429) back off and retry forever.
void ensurePaired(WiFiClientSecure& client, const String& relayUrl,
                  const String& deviceId, const String& factorySecret);

}  // namespace pair
