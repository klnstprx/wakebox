# Quickstart

Turn an ESP32 board into a WakeBox and wake your home computer from anywhere.
Plan for about 20 minutes, plus the one-time computer setup.

## What you need

- **An ESP32 board.** Tested: a classic ESP32 development board with an
  ESP32-D0WD-V3 chip, 4 MB flash and a CP210x USB chip (the common "ESP32
  DevKit" style, PlatformIO `esp32dev`). Experimental builds are also provided
  for ESP32-S3 (`esp32s3-cdc` for native USB and `esp32s3-uart` for UART
  bridge boards); ESP32-S2/C3 boards need a separate build. If you get another
  board working, please [tell us](../README.md#other-boards).
- **A USB data cable** (some cables only charge) and a permanent USB power supply
  for the board.
- **A desktop browser with Web Serial** (such as Chrome, Edge, or Firefox 161+).
  Mobile browsers do not support Web Serial for USB flashing.
- **A 2.4 GHz Wi-Fi network.** The ESP32 can't join 5 GHz-only networks.
- **A computer to wake**, connected by Ethernet to the same network and prepared
  for Wake-on-LAN. Follow [Preparing a computer for Wake-on-LAN](WAKE-ON-LAN.md)
  first and note its MAC address.
- **A relay.** Either an invite to the hosted relay at wakebox.tech (request one
  at <https://wakebox.tech/#request-access>), or [your own relay](SELF-HOSTING.md).

## 1. Flash and pair over USB

1. Open your relay's setup page, for example <https://wakebox.tech/setup>, and
   stay on the **New board** tab.
2. Plug the ESP32 into your computer with the USB cable.
3. Select **Connect and install**, pick the board's serial port, and check
   **Erase device** on a first install. When installation finishes, click
   **Done**.
4. Enter your invite code in step 2 and select **Pair this board**. Setup reads
   the board's temporary Wi-Fi credentials and sends the relay pairing code
   directly over USB.

## 2. Connect it to your home Wi-Fi

1. On your computer or phone, join the board's temporary `WakeBox-...` network
   using the password shown in step 3, then open <http://192.168.4.1/>.
2. Choose your home 2.4 GHz Wi-Fi, enter its password, and click **Connect and
   finish**. Your Wi-Fi password stays on the board.
3. Reconnect to your normal network and go back to the original setup tab. Keep
   that tab open: when pairing finishes it shows your **private dashboard
   link**.

## 3. Save your dashboard link

The link is your only key to the dashboard; there is no account or password.
Anyone who has it can wake your computers, so treat it like a password.

- Save it in your password manager or bookmarks.
- On a phone, open it and use **Add to Home Screen** for a one-tap app.

If you lose it, you can replace it with [Recover access](USAGE.md#recovery-and-wi-fi-changes);
your saved computers are kept and old links stop working.

## 4. Add your computer and test

1. Move the ESP32 to its permanent spot near your router and power it from a USB
   charger. The dashboard shows **Online** once it connects.
2. Under **Add a PC**, enter a name and the computer's MAC address.
3. Put the computer to sleep and press its wake button. You should see
   **Delivered to your WakeBox** and the computer should start.
4. Try again from outside your home, for example on your phone's mobile data.

The dashboard can confirm that the board received the request, but not that the
computer turned on. If it doesn't wake, see the
[troubleshooting list](WAKE-ON-LAN.md#if-the-computer-doesnt-wake).

## Later

Wi-Fi changes, access recovery, and settings-preserving USB updates are verified
on the tested `esp32dev` board (`ESP32-D0WD-V3 / CP2102`).
Keep your dashboard link saved before trying them.

- **Change Wi-Fi or recover a lost link:** hold the board's BOOT button for ten
  seconds, then follow [Recovery and Wi-Fi changes](USAGE.md#recovery-and-wi-fi-changes).
- **Update the firmware:** run the installer again over USB and *don't* erase;
  your registration and computers are kept.
- **Delete your data:** see the relay's privacy page (for the hosted relay,
  <https://wakebox.tech/privacy>).
