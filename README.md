# Sonica Setup

Connects an **OPPO Sonica** Wi-Fi speaker to your network and controls it from a
computer, without the original app.

- **Sonica Setup** is a wizard that connects the speaker to Wi-Fi.
- **sonica** is a command-line tool that does the same and also controls the
  speaker: volume, mute, name, restart and more.

This is an unofficial project. It is not affiliated with or endorsed by OPPO or
MediaTek. OPPO and Sonica are trademarks of their owners.

## What has been tested

Everything was tested on **one speaker** (firmware Sonica-33-0511) and one Mac.

| Part | State |
|---|---|
| Wizard and `setup` on macOS | work |
| Reading data, volume, mute, rename, restart | work |
| `connect-ap` | unreliable, see [Known problems](#known-problems) |
| `reset` | not tried |
| Setup of a speaker connected with a cable | not tried with this version |
| Windows | builds, but has **never been run** |
| Sonica DAC | not tested, see below |

Reports about other devices and systems are welcome.

## Download

Get the files from the Releases page. They are not signed with a paid
certificate, so the system warns about them:

- **macOS** (13 or later): open the app once, then go to System Settings >
  Privacy & Security and click **Open Anyway**. Also allow access to the local
  network when asked: nothing works without it.
- **Windows** (10 or later, x64): in the SmartScreen window click **More info**,
  then **Run anyway**. Allow access to private networks in the firewall.

`SHA256SUMS.txt` contains the checksums.

## Connecting the speaker

1. **Turn Wi-Fi 6 (802.11ax) off** in the router settings for the band your
   computer uses. The speaker cannot decode its signal. You can turn it back on
   afterwards. Your computer must use Wi-Fi: a cable is not enough.
2. Hold **Mute** and **Volume -** on the speaker until it blinks blue. This
   erases its network settings.
3. Start the wizard and follow it, or run:

       sonica setup "MyNetwork" --name "Kitchen"

At the end the speaker restarts and plays a sound.

On Windows the program cannot check the Wi-Fi mode. The wizard asks you to choose
the Wi-Fi connection; `sonica setup` needs its address in `--iface-ip`.

### Sonica DAC

The original app sets up the DAC in the same way but with a different tag. Nobody
has tried it with this program. On the DAC choose Network Setting > New
Connection, then run:

    sonica setup "MyNetwork" --custom "(AP)&1"

## Controlling the speaker

    sonica about
    sonica volume 30
    sonica rename "Kitchen"
    sonica help              # all commands

The speaker is found automatically. If there are several, choose one with
`--speaker <IP>` or the `SONICA_SPEAKER` variable. `-v` shows the traffic with
passwords masked.

## Security

**The speaker gives its Wi-Fi password in clear text to any device on the local
network that asks for it.** It is part of the firmware, and this program cannot
change it. Control commands are not authenticated either. Consider putting the
speaker in a separate network and never expose its ports to the internet.

During setup the network password is broadcast over the air, encrypted with a key
that is the same for all devices. Someone nearby who records it can recover the
password.

## Known problems

- **`connect-ap`** may leave the speaker in its old network with the light
  blinking orange. `sonica restart` clears the light. To change networks
  reliably, reset the speaker and set it up again.
- **After setup** the speaker once dropped off the network until it was unplugged.
  That is why setup ends with a restart.
- **`wifi-scan`** takes about 10 seconds and slows down the speaker meanwhile.
- **`ring`** is audible even when the speaker is muted.

## Building

Go is required; the version is in `go.mod`. On macOS:

    packaging/build.sh      # everything, into bin/
    go test ./...

The command-line tool alone builds anywhere with `go build ./cmd/sonica`.

To read data from a real speaker without changing its settings:

    SONICA_SPEAKER=<IP> go test -count=1 -run Live -v ./internal/speaker

Pushing a tag such as `v0.1.0` builds a draft release on GitHub.

| Directory | Contents |
|---|---|
| `internal/elian` | setup packets and their transmission |
| `internal/speaker` | commands and messages from the speaker |
| `internal/setup` | the setup scenario, shared by both programs |
| `internal/discover` | search on the local network |
| `internal/netinfo` | the computer's Wi-Fi state (macOS only so far) |
| `cmd` | the command-line tool and the wizard |
| `packaging` | build scripts and the icon; run `icon/build.sh` after changing `icon.svg` |

The protocol is described in [docs/protocol.md](docs/protocol.md).

## License

[MIT](LICENSE)
