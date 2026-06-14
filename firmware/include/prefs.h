#pragma once

#include <Arduino.h>

namespace prefs {

void begin();  // open NVS namespace "wakebox" + seed absent keys from build flags

String deviceId();  // all getters return "" when the key is absent
String factorySecret();
String wifiSsid();
String wifiPass();
String deviceToken();
String relayUrl();
bool wifiOk();

void setWifi(const String& ssid, const String& pass);
void setWifiOk();  // set after first successful STA join
void setDeviceToken(const String& token);
void clearWifi();       // remove wifi_ssid, wifi_pass, wifi_ok
void clearUserState();  // clearWifi() + remove device_token; device_id/factory_secret/relay_url SURVIVE

}  // namespace prefs
