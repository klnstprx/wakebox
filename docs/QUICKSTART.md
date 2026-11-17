# Quickstart

Turn an ESP32 board into a WakeBox and wake your home computer from anywhere.
Plan for about 20 minutes, plus the one-time computer setup.

## What you need

- **An ESP32 board.** Tested: a classic ESP32 development board with an
  ESP32-D0WD-V3 chip, 4 MB flash and a CP210x USB chip (the common "ESP32
  DevKit" style, PlatformIO `esp32dev`). Other boards with the original ESP32
  chip may work but are untested; ESP32-S2/S3/C3 boards need a different build.
  If you get another board working, please [tell us](../README.md#other-boards).
- **A USB data cable** (some cables only charge) and a permanent USB power supply
  for the board.
- **Chrome, Edge or another Chromium browser on a desktop computer.** Installing
  uses Web Serial, which Firefox and Safari don't support.
- **A 2.4 GHz Wi-Fi network.** The ESP32 can't join 5 GHz-only networks.
- **A computer to wake**, connected by Ethernet to the same network and prepared
  for Wake-on-LAN. Follow [Preparing a computer for Wake-on-LAN](WAKE-ON-LAN.md)
  first and note its MAC address.
- **A relay.** Either an invite to the hosted relay at wakebox.tech (request one
  at <https://wakebox.tech/#request-access>), or [your own relay](SELF-HOSTING.md).

## 1. Install the firmware

1. Open your relay's setup page, for example <https://wakebox.tech/setup>, and
   enter your invite.
2. Plug the ESP32 into your computer with the USB cable.
3. Select **Connect and install** and pick the board's serial port. On a first
   install, choose to **erase** the board. Wait for the installer to finish, then
   close its dialog.

## 2. Connect it to your Wi-Fi and register

1. Select **Read setup details**. The page shows the board's temporary setup
   network and password.
2. Select **Register this board** and copy the **setup code**.
3. On your computer or phone, join the board's setup network using that
   password, then open <http://192.168.4.1/>.
4. Choose your home Wi-Fi, enter its password, paste the setup code and submit.
   Your Wi-Fi password stays on the board.
5. Reconnect to your normal network and go back to the original setup tab. Keep
   that tab open: when registration finishes it shows your **private dashboard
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

Wi-Fi changes, access recovery and settings-preserving updates are implemented
and covered by automated tests, but are still being verified on real boards.
Keep your dashboard link saved before trying them.

- **Change Wi-Fi or recover a lost link:** hold the board's BOOT button for ten
  seconds, then follow [Recovery and Wi-Fi changes](USAGE.md#recovery-and-wi-fi-changes).
- **Update the firmware:** run the installer again over USB and *don't* erase;
  your registration and computers are kept.
- **Delete your data:** see the relay's privacy page (for the hosted relay,
  <https://wakebox.tech/privacy>).
