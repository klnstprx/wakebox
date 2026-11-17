# Preparing a computer for Wake-on-LAN

WakeBox can only wake a computer that is set up to accept a Wake-on-LAN
"magic packet". Do this once per computer, before adding it to your dashboard.
These are general instructions: menus differ between motherboards and operating
system versions, and not every computer supports every sleep state. WakeBox has
been tested with a Linux PC; other systems are described here but not yet
verified.

## What must be true

- **Wired Ethernet.** Wake-on-LAN over Wi-Fi rarely works. Connect the computer
  by cable to your router or a switch.
- **Same local network as the WakeBox.** The board sends the packet to the
  broadcast address of its own Wi-Fi subnet (UDP port 9, three times). Guest
  networks, "client isolation", and separate VLANs stop it from reaching the
  computer.
- **Power stays on.** The computer must stay plugged in (a switched-off power
  strip cuts the network card's standby power), and the WakeBox needs a
  permanent USB power supply.
- **Asleep or shut down, not unplugged.** Waking from sleep works on most
  computers. Waking from "shut down" depends on the motherboard and operating
  system settings below.

## 1. Firmware (BIOS/UEFI)

Restart, enter setup (usually Del, F2 or F10), and look for:

- **Enable:** "Wake on LAN", "Power On By PCI-E", "Resume by PCI-E device",
  "Wake from onboard LAN" or similar.
- **Disable:** "ErP Ready", "EuP 2013", "Deep Sleep" or other low-power-off
  modes. These switch off the network card when the computer is shut down.

Save and exit.

## 2. Operating system

### Windows

1. Open **Device Manager** → **Network adapters** → your Ethernet adapter →
   **Properties**.
2. **Power Management:** tick *Allow this device to wake the computer* and
   *Only allow a magic packet to wake the computer*.
3. **Advanced:** set *Wake on Magic Packet* to *Enabled* (names vary; also
   enable *Shutdown Wake-On-Lan* if present).
4. To wake from shut down, turn off Fast Startup: **Control Panel** → **Power
   Options** → **Choose what the power buttons do** → untick *Turn on fast
   startup*.

### Linux

Find the interface name with `ip link`, then check and enable:

```sh
sudo ethtool enp3s0 | grep Wake-on      # "g" in "Wake-on:" means magic packet is on
sudo ethtool -s enp3s0 wol g            # enable until the next reboot
```

Make it permanent with NetworkManager:

```sh
nmcli connection show                   # find the wired connection name
sudo nmcli connection modify "Wired connection 1" 802-3-ethernet.wake-on-lan magic
```

or with systemd-networkd, add `WakeOnLan=magic` under `[Link]` in a `.link`
file for the interface.

### macOS

**System Settings** → **Battery** (laptops) or **Energy** (desktops) → enable
**Wake for network access**. Macs wake from sleep this way, not from shut down.
Not yet tested with WakeBox.

## 3. Find the MAC address

The MAC address identifies the Ethernet adapter, written as six pairs such as
`AA:BB:CC:DD:EE:FF`. Use the wired adapter's address, not the Wi-Fi one.

| System | Command | Look for |
|---|---|---|
| Windows | `getmac /v` or `ipconfig /all` | "Physical Address" of the Ethernet adapter |
| Linux | `ip link` | `link/ether` under the wired interface |
| macOS | `ifconfig en0 \| grep ether` | the `ether` value (the interface may not be `en0`) |

Your router's list of connected devices usually shows it too.

## 4. Test it

Add the computer to your WakeBox dashboard, put it to sleep, and press its wake
button while you're still at home. If that works, shut it down and try again;
then try from another network, such as your phone on mobile data.

The dashboard reports what it can see:

- **Online** means the WakeBox is connected to the relay.
- **Delivered to your WakeBox** means the board received the request and sends
  the magic packet. Neither the board nor the relay can see whether the
  computer actually turned on.
- **Your WakeBox didn't respond** means the board didn't pick the request up
  within a couple of seconds. If the board is offline, nothing is sent. If it
  was briefly unreachable, it may still send the wake when it reconnects.

## If the computer doesn't wake

- Check the MAC address belongs to the wired adapter and is typed correctly.
- Confirm the WakeBox shows **Online** and that the computer is connected by
  cable to the same network as the board's Wi-Fi (not a guest network).
- Recheck the firmware settings, especially ErP/Deep Sleep, and Windows Fast
  Startup.
- Try waking from sleep first; if sleep works but shut down doesn't, the
  remaining problem is in the firmware or OS power settings.
- On Linux you can confirm the packet arrives while the computer is awake:
  `sudo tcpdump -ni enp3s0 udp port 9` should show three packets per wake.
