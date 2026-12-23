# OPPO Sonica protocol

Notes on how the speaker is set up and controlled, for interoperability. They come
from studying the Android app (2.3.9) and from experiments with one speaker
(firmware Sonica-33-0511, MediaTek MT85xx). Statements marked *(app)* were only
seen in the app and not tried.

## Setup: MediaTek Elian SmartConnection

A speaker in setup mode is not on any network. It listens to the air and reads
the destination addresses of multicast frames, which Wi-Fi does not encrypt. The
data is therefore placed in the addresses; the payload is random.

### Conditions

- The sender must use Wi-Fi: the tested router did not forward this multicast from
  Ethernet to Wi-Fi or between bands.
- The sender's band must not use 802.11ax. The speaker listens to both 2.4 and
  5 GHz, but does not decode HE frames. Confirmed by changing one setting at a time:

| Sender | Mode | Result |
|---|---|---|
| 5 GHz | ax | no answer |
| 2.4 GHz | ax | no answer |
| 2.4 GHz | n | works |
| 5 GHz | ac | works |

### Packets

Both versions encrypt with AES-128-ECB, zero padding and the fixed key
`McdwCnwCdss2_18p`. PMK is PBKDF2-HMAC-SHA1(password, SSID, 4096 iterations,
32 bytes).

**V2**, whose bytes sum to 0 modulo 256:

| Offset | Size | Value |
|---|---|---|
| 0 | 6 | target MAC, `ff` x 6 for any device |
| 6 | 3 | `04 00 0c` |
| 9 | 1 | length of the encrypted part |
| 10 | 1 | checksum |
| 11 | 1 | `00` |
| 12 | | encrypted records: type, length, value |

Records: `02` SSID, `03` password, `05` PMK, `7f` custom string. The password and
PMK are omitted for an open network.

**V1**: target MAC (6), plaintext length, authentication mode (`00`), SSID length,
password length, then the encrypted SSID, password and `01 20` PMK.

The custom string is the last two octets of the sender's IP address and a tag:

| | Speaker | Sonica DAC *(app)* |
|---|---|---|
| Wi-Fi | `(AP)&0` | `(AP)&1` |
| Ethernet cable | `(WD)&0` | `(WD)&1` |
| Hidden network *(app)* | `(HD)&0` | `(HD)&1` |

For a cable connection the SSID and the password are single spaces. Plugging the
cable in is not enough: without Elian the wired interface stays silent.

### Transmission

UDP to port 8888, two sequences per version, repeated in a loop:

- synchronisation: `234.18.18.18`, `234.19.19.19`, `234.20.20.20`, then
  `234.21.m0.m1`, `234.22.m2.m3`, `234.23.m4.m5` with the target MAC;
- data: `234.(21+i).b[2i].b[2i+1]` for each pair of packet bytes.

Datagrams are 18 bytes long in V1 and 19 in V2, except the first synchronisation
datagram of V2, which has 18. One datagram of every sequence is sent each 10 ms,
evenly spaced.

### Completion

1. The speaker joins the network and broadcasts to UDP port 18800:
   `<name> REPORT ADDRESS TO OREMOTE: <ip>:9364 <mac> BROADCASTTYPE:<n>`.
   The type was 0 after Elian, 1 after power-on and 2 in answer to a search.
2. The client must send `addMultiSpeaker` with an empty list. Until then the
   speaker accepts commands but sends no data.

## Search

Send `NOTIFY OREMOTE LOGIN` by broadcast to UDP port 7625. A configured speaker
answers to the sender's port with the line above. After a rename it answers with
the old name until it is restarted. The speaker also announces `_airplay._tcp` and
`_raop._tcp` by Bonjour (model `MT85XX-BDP`).

## Commands

    GET http://<speaker>:9364/<command>_<client ip>:14361?<URL-encoded JSON>

`/soundeventcommand` uses port **9500**. The JSON contains `connectId`
(`<client ip>:14361`), `msgId` (`<app id>_<milliseconds>`) and the fields of the
command. The reply, `{"success":true}`, only means that the command was accepted.

Data arrives separately: the speaker sends `GET /sendPushMsg?{"msgType":N,...}` to
the client's port 14361 or one of 24361, 34361, 44361, 54361 and 4361. Names of the
message types are in `internal/speaker/msgtypes.go`.

A session starts with `/apptimeeventcommand` (current time) and `/loginspeaker`
(`appId`, `deviceName`). Every `appId` is stored in the speaker for good, even after
a factory reset, so a client should always use the same one.

| Command | Type field and value | Answer |
|---|---|---|
| `/speakergroupeventcommand` | `speakerGroupEventType`: `getGroupList` | 1205 |
| | `addMultiSpeaker` | 1205 |
| | `changeSpeakerGroupName` | 1221, 1224 |
| `/setupcommand` | `setupEventType`: `getAboutInfo` | 2370 |
| | `getSetupInfo` | 2580 |
| | `getSpeakerVersion` | 3013 |
| | `getIndicatorInfo` | 2380 |
| | `getSoundEffectInfo` | 2504 |
| | `getBluetoothInfo` | 2101 |
| | `restartSpeakerMulti` | none; back in about 20 s |
| | `resetSpeakerMulti`, `type` 0 network, 1 settings, 2 factory | none |
| `/soundeventcommand` | `soundEventType`: `getSpeakerVolumeList` | 1501 |
| | `setSingleSpeakerVolume` | |
| | `speakerSetMute`, `speakerUnMute` | |

These have no suffix in the path and use port 4361 in `connectId`:

| Command | Meaning | Answer |
|---|---|---|
| `/scanwirelessap` | networks the speaker can see | 1000 |
| `/connectwirelessap` | join `ssid` with `password`; `auth` is 1, or 0 without a password | often none |
| `/getelian` | the speaker's own Elian data, **including the Wi-Fi password** | 3300 |

`/speakerringeventcommand` has neither a suffix nor JSON and plays a sound.

### Peculiarities

- `speakerMute` in 1501 is inverted: `true` means the sound is on.
- After a volume change 1501 contains the old value for a moment.
- `networkConnection` in 2370 is 1 for a cable and 2 for Wi-Fi.
- `platformType` in 1205 is 3 for a Sonica DAC *(app)*.
- `connectWifi`, `wiredConnection` and `getWifiList` of `/setupcommand` are accepted
  and ignored.
- The type 1 and 2 resets both erased the network, name and volume; no difference
  between them was found.

## Indicator

| Light | Meaning |
|---|---|
| blinking blue | setup mode |
| blinking yellow or orange | configured but not on the network |
| solid or off | normal |

Mute and Volume - reset the network; Mute and Volume + start Bluetooth pairing.
