#pragma once

enum class LedMode { Connecting, Idle, WakeBurst, ApMode, CredsBad, Fatal };

void setLedMode(LedMode m);
void startLedTask();  // creates the FreeRTOS task pinned to core 0
