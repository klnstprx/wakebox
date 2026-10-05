#pragma once

#include <Arduino.h>
#include <WiFiClientSecure.h>

#include "prefs.h"

namespace enrollment {

struct SetupCode {
  String enrollmentId;
  String setupSecret;
  String relayOrigin;
  String purpose;
};

String randomSecret();
String randomDeviceId();
bool parseSetupCode(const String& raw, SetupCode& out);
prefs::PendingEnrollment proposed(const SetupCode& code);

// Redeems the persisted pending record. Returns HTTP status, negative for a
// transport failure, and commits active credentials on a valid 200 response.
int redeemPending(WiFiClientSecure& client);

}  // namespace enrollment
