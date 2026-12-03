#pragma once

#include <stdint.h>
#include <stddef.h>
#include <stdbool.h>

// `rssi` of a foreign entry heard only through its AP: the client
// itself never transmitted this window, so there is no signal of its own.
#define DEVICE_RSSI_NONE INT8_MIN

// One unique MAC seen during the current window.
typedef struct {
    uint8_t  mac[6];
    int8_t   rssi;        // strongest RSSI seen this window (or DEVICE_RSSI_NONE)
    uint8_t  channel;
    uint16_t frames;      // how many frames counted for this MAC this window
    bool     random_mac;  // locally-administered bit set (MAC randomization)
    uint32_t fp;          // probe request fingerprint, 0 = no probe this window
    uint8_t  ap[6];       // foreign only: BSSID of the other router
} device_t;

// Enables promiscuous mode (mgmt + data) on the associated channel and
// fills three per-window tables:
//
//   devices — radios this board heard transmitting (addr2): stations of
//             our router and unassociated phones (probe requests).
//             Access points are left out (beacons, probe responses, the
//             AP's side of data traffic), and so are clients of other
//             routers (see foreign). RSSI is the device's own signal.
//             For probe requests `fp` hashes the capabilities the phone
//             advertises: it survives MAC randomization, so throwaway
//             MACs with the same fp most likely belong to one device
//             (or to identical phone models on the same OS version).
//
//   relayed — hosts whose frames our AP forwarded into the 2.4 GHz BSS
//             (addr3 of FromDS frames sent by our BSSID). This is how
//             clients on the 5 GHz SSID, and wired hosts, show up on a
//             2.4 GHz radio: the router repeats their broadcast/multicast
//             (mDNS, ARP, SSDP…) on every band. The radio signal is the
//             AP's, so rssi/channel mean nothing for these entries.
//
//   foreign — clients of other routers on our channel, with `ap` set to
//             that router's BSSID. From the client's own frames to its
//             AP (ToDS data, auth/assoc/action), which carry its RSSI,
//             and from the AP's frames to it (FromDS: addr1 if unicast,
//             addr3 if the AP repeats the client's broadcast), which
//             leave rssi = DEVICE_RSSI_NONE unless the client also
//             transmitted this window.
//
// Call once, after Wi-Fi is associated.
void sniffer_start(void);

// Copies the current window into `devices`, `relayed` and `foreign`
// (each must hold CFG_MAX_DEVICES entries), stores the counts and
// clears the tables for the next window.
void sniffer_collect(device_t *devices, size_t *n_devices,
                     device_t *relayed, size_t *n_relayed,
                     device_t *foreign, size_t *n_foreign);
