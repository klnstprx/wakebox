#pragma once

#include <Arduino.h>

namespace prefs {

struct PendingEnrollment {
  String enrollmentId;
  String setupSecret;
  String purpose;
  String deviceId;
  String pollingToken;
  String recoverySecret;
  String relayOrigin;
};

void begin();

String wifiSsid();
String wifiPass();
bool wifiOk();
void setWifi(const String& ssid, const String& pass);
void setWifiOk();
void clearWifi();

bool enrolled();
String deviceId();
String deviceToken();
String recoverySecret();
String relayUrl();

bool hasPendingEnrollment();
PendingEnrollment pendingEnrollment();
void savePendingEnrollment(const PendingEnrollment& pending);
bool completePendingEnrollment(const String& returnedDeviceId);
void replacePendingForRecovery(const PendingEnrollment& pending);

bool setupRequested();
void requestSetup();
void clearSetupRequest();
bool setupSeen();
void markSetupSeen();

}  // namespace prefs
