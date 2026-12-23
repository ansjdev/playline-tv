**English** · [Português (Brasil)](README.pt-BR.md)

# Playline TV

[![CI](https://github.com/ansjdev/playline-tv/actions/workflows/ci.yml/badge.svg)](https://github.com/ansjdev/playline-tv/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/ansjdev/playline-tv)](https://github.com/ansjdev/playline-tv/releases)
[![License: MIT](https://img.shields.io/badge/license-MIT-green)](LICENSE)
[![Image](https://img.shields.io/badge/ghcr.io-playline--tv-blue)](https://github.com/ansjdev/playline-tv/pkgs/container/playline-tv)

Any web page full screen on your TV, with a Spotify player bar under it. Anyone on the Wi-Fi picks
**Playline** in Spotify's device list and the music plays on the TV, with the cover, progress,
synced lyrics and the QR code of your Jam.

Made for TVs that cannot run two apps at once: the page and the music come from one browser tab.

![Player at the bottom, over a wind map](docs/images/player-bottom.jpg)

| Player on top | Player on the right |
|---|---|
| ![Player on top](docs/images/player-top.jpg) | ![Player on the right](docs/images/player-right.jpg) |
| **Player on the left** | **One line** |
| ![Player on the left](docs/images/player-left.jpg) | ![One line at the bottom](docs/images/one-line-bottom.jpg) |
| **One line on the side (rail)** | |
| ![One line on the side](docs/images/one-line-side.jpg) | |

Sites shown: Windy, Wikipedia, NASA Eyes and Kaspersky Cybermap. The song is simulated for the
pictures and its lyric lines are placeholders. The album covers belong to their owners.

## Quick start

| Windows (PC) | Linux (PC) | Docker (server) |
|---|---|---|
| Download `playline-windows-amd64.zip` from [Releases](https://github.com/ansjdev/playline-tv/releases), unzip, double-click `playline.exe` and answer the 3 questions | Download `playline-linux-<arch>.tar.gz`, unpack, run `./playline` and answer the 3 questions | `cp .env.example .env`, fill `SOLOIST_API_KEY`, then `docker compose up -d` |

Then open the address it shows (`http://<this machine>:8080`) in the TV browser, press **Começar**
and pick a site on the start screen. Settings live at `/admin`, with the remote.

The 3 questions: your Soloist key ([create one](https://developer.spotify.com/dashboard/soloist),
typed hidden), a numeric admin password (Enter = Playline makes one and keeps it) and the device name
(Enter = "Playline"). It then downloads the Soloist and ffmpeg from their official sources and offers
the firewall rules.

```sh
# Docker, from a clone of this repository
cp .env.example .env
docker compose up -d
docker compose logs playline   # shows the address and, on the first start, the admin password
```

## Firewall

| What | Protocol / port | Why |
|---|---|---|
| TV page | TCP `PORT` (8080) | The TV opens the player and downloads the sound |
| Stretched site | TCP `STRETCH_PORT` (`PORT`+1, 8081) | Only with **Stretch the site** on: the TV opens the site through Playline |
| Spotify Connect discovery | UDP 5353 (mDNS) | Phones find the device in the list |
| Spotify Connect hand-over | TCP, a port the Soloist picks on each start | The phone hands the session to the device. Windows: a rule for `soloist.exe`; Linux: TCP from the home network only |
| Soloist API | TCP `WS_PORT` | **Not opened**: it only listens on `127.0.0.1` |

Only the **Private / local** network, never Public, nothing towards the internet.

- **Windows:** `playline firewall add` shows the rules and asks for administrator rights once
  (program rules for `playline.exe` and `soloist.exe`, Private profile). `playline firewall remove`
  takes them away. If your Wi-Fi is set as **Public**, Windows blocks the TV and the phone:
  Settings → Network & internet → Wi-Fi → Network profile: **Private**. `playline doctor` warns,
  and it also counts the rules Windows creates when you click "Allow" on its own prompt.
- **Linux:** with `ufw` or `firewalld` on, the assistant shows the commands and runs them with
  `sudo` only if you say yes.
- **Docker:** the server's firewall applies, same ports.
- **VPN on:** the announcement may leave through the VPN and phones won't see the device. Playline
  repeats it on the home network (`MDNS_RELAY`); `playline doctor` tells you if this is the case.

```sh
# ufw
sudo ufw allow proto tcp to any port 8080,8081 comment "Playline TV"
sudo ufw allow proto udp to any port 5353 comment "Playline TV mDNS"
sudo ufw allow from 192.168.1.0/24 to any port 1024:65535 proto tcp comment "Playline TV Connect"   # your home network
# firewalld
sudo firewall-cmd --permanent --add-port=8080/tcp --add-port=8081/tcp
sudo firewall-cmd --permanent --add-service=mdns
sudo firewall-cmd --permanent --add-rich-rule='rule family="ipv4" source address="192.168.1.0/24" port port="1024-65535" protocol="tcp" accept'
sudo firewall-cmd --reload
```

## Portable

Nothing is installed. On the first start Playline creates `playline-data/` next to the executable
with everything it uses: `playline.env`, `settings.json`, the Soloist and its session, ffmpeg (on
Windows), the capture helper (Windows) and `logs/`. Closing the window ends everything it opened,
even if the process is killed. Deleting the folder removes every trace.

- **Update:** replace the executable; `playline-data/` stays.
- **Windows SmartScreen:** the executable is not signed, so Windows warns on the first run: **More
  info → Run anyway**. Check the file against `SHA256SUMS` on the release page.

## Configuration

**`.env` (or `playline-data/playline.env`)**: only what needs a restart.

| Variable | What it is |
|---|---|
| `SOLOIST_API_KEY` | Soloist key (required). Never leaves the server |
| `ADMIN_PASSWORD` | `/admin` password, digits only, 4 to 8. Empty = Playline makes a 6-digit one on the first start, shows it and keeps it in `playline-data/playline.env` (Docker: the `/data` volume). Erase it there to get a new one |
| `DEVICE_NAME` | Name in Spotify's device list (default `Playline`) |
| `PORT` · `WS_PORT` | TV page port (8080) · local Soloist API, never opened to the network (9123) |
| `STRETCH_PORT` | Port of the stretched site (**Stretch the site** in `/admin`). Empty = `PORT`+1 |
| `BITRATE` | Sound quality sent to the TV, kbit/s (192) |
| `LAN_IP` · `MDNS_RELAY` | Home network IP (empty = automatic) · repeat the announcement (`auto`, `on`, `off`) |
| `AUDIO_DEVICE` | Windows only: `auto` (looks for a virtual output so the PC stays silent), `padrao` or an output name |
| `ALLOWED_HOSTS` | Extra names Playline may be opened by, comma separated (e.g. a reverse proxy domain). IP addresses, `localhost`, single names and `.local`/`.lan`/`.home.arpa`/`.internal` always work |

**`/admin`**: everything about the screen, applied live without reloading the TV or stopping the
music. Remote: ↑↓ pick the row, ←→ change it, OK confirms, Back closes. On the TV itself, press an
arrow on the player and choose **Ajustes**: the same panel opens over the player.

| Setting | Values (default) |
|---|---|
| Page | Saved site / container HTML (if mounted) / **Trocar site** goes back to the start screen |
| Interactive page | Yes / **No** (like OBS "interact": No = display only) |
| Stretch the site | Yes / **No**: a site drawn at a fixed size (a 1920×1080 dashboard that scales itself to fit) fills the whole area instead of leaving empty bands. Wider areas get more width, taller ones (side bar, portrait TV) more height; nothing is distorted |
| Player position | **Bottom** / Top / Left / Right (left and right become a column) |
| Player mode | **Full** / One line / No bar (sound only). One line on the left or right is a thin rail as wide as the cover, with the song standing up |
| Size | Minimum = the full player, steps of 0.5 rem; same look in 1080p and 4K |
| Lyrics · Jam | **On** / Off |
| Up next (A seguir) | **On** / Off: the next song in the queue, in place of the right lyrics column (under the lyrics in a side column, at the end of the bar in One line, at the foot of the rail) |
| Free the device when idle | 15 / **30** / 60 min / never |

## Custom HTML and security

Mount your own page at creation time and choose **Page → HTML do container** in `/admin`:

```yaml
    volumes:
      - ./page.html:/config/page.html:ro
```

It runs in an iframe with `sandbox="allow-scripts"` and no `allow-same-origin`, served with its own
Content Security Policy: it has an opaque origin and cannot reach the player, the cookies, the
storage or the API. The saved site runs in a sandboxed iframe with `referrerpolicy="no-referrer"`;
when not interactive it is also `inert`. Every route that changes something needs JSON, the
`X-Playline` header and the same origin, and the admin ones also need the session cookie
(`HttpOnly`, `SameSite=Strict`). Playline only answers when opened by an IP address or a local
name (plus `ALLOWED_HOSTS`), so a website cannot point its own domain at your PC to reach the API
(DNS rebinding), and the site check never fetches addresses of the PC itself. Sites that forbid being framed (`X-Frame-Options`,
`frame-ancestors`) cannot be shown; Playline checks this before saving.

**Stretch the site** serves the saved site through Playline on `STRETCH_PORT` and adds a small
script to its pages that finds the fixed-size stage and reshapes it. That port is another origin
than the player's: the site still cannot reach the player, the storage or the API, and Playline's
session cookie is removed from everything sent to it. The site's own rules still apply (one that
refuses frames stays refused), addresses of the PC itself are never fetched, and sites that
already follow the window are left as they are.

## Why the Soloist and audio capture

Spotify has no web player API for a TV browser. **Spotify Soloist** is Spotify's official headless
Connect device: Playline runs it, captures only its sound, cuts it into 1-second pieces with ffmpeg
and the TV plays them with a 6-second reserve, so short network drops are never heard. Lyrics come
from [LRCLIB](https://lrclib.net) and follow the sound actually coming out of the TV.

The weak points, plainly:

- Soloist keys and builds expire every 90 days. Playline renews the build from Spotify's official
  link by itself, a few days before, and tells you in `/admin` if it can't.
- Spotify does not allow redistributing the Soloist, so it is downloaded on first start and never
  included in releases or the image.
- Docker Desktop (Windows/macOS) cannot announce devices on the home network: use the executable
  there, or WSL with mirrored networking ([example](examples/windows-wsl)).

> [!WARNING]
> Spotify Premium is required to play on Spotify Connect devices such as Playline. It is for your local network
> only: do not expose it to the internet. Tested on a Samsung TV (Tizen 9); other TV browsers with
> Media Source Extensions should work, and there is an MP3 fallback for the rest.

## Routes

| Route | What |
|---|---|
| `/` | TV page |
| `/admin` | Settings (password) |
| `/jam` | Paste a Jam link from the phone |
| `/page` | The container HTML (sandboxed) |
| `/live/info` · `/live/init` · `/live/seg` | Sound in 1 s fMP4 pieces with the server time of each (`X-Wall`) |
| `/stream.mp3` | Continuous MP3 fallback |
| `/api/events` | Live state, settings and playback (Server-Sent Events) |
| `/api/state` · `/api/lyrics` · `/api/jam.svg` | Snapshot · synced lyrics · Jam QR code |
| `/api/health` | Health check (also `playline health`) |

## Update and remove

- **Executable:** replace it to update; delete the folder to remove. On Windows run
  `playline firewall remove` first if you added the rules.
- **Docker:** `docker compose pull && docker compose up -d` to update;
  `docker compose down -v` removes the container and its data.

## Troubleshooting

`playline doctor` (or `docker compose exec playline playline doctor`) checks the configuration, the
Soloist, ffmpeg, the sound, the network, VPNs, the firewall and the server, and prints the exact fix
for each problem. It never prints the key or the password. A short version runs on every start;
its warnings show in the log and in `/admin`.

```text
playline-data/logs/playline.log      everything Playline did (rotates at 5 MB)
playline-data/soloist.log            the Soloist's own output
[tv 192.168.1.50] som: tocando em pedaços   the TV reports what its player is doing
```

## Project layout

```text
cmd/playline/        the executable: assistant, serve, doctor, firewall, health
internal/            Go packages: audio (capture, clock, fMP4, MP3), soloist, httpapi, settings,
                     auth, lyrics, palette, mdns, doctor, setup, fetch, platform, supervisor
web/                 the TV page, /admin and /jam (Vite + TypeScript, no framework), embedded
capture/             Windows capture helper (Rust, WASAPI process loopback), built by CI
docker/ Dockerfile   the image (ffmpeg + PulseAudio)
examples/            compose files for a Linux host, Windows WSL and a custom HTML page
docs/                how it works
```

## Tests

Go unit tests, front tests (vitest), a weight budget for the TV page (25 KB of JS and 8 KB of CSS,
gzip) and smoke tests of the executable and the container run in CI on Linux and Windows. See
[tests/README.md](tests/README.md).

## Roadmap

- macOS (needs a way to capture only the Soloist's sound).
- Signed Windows executable.
- More TV models tested.

## Legal

Not affiliated with Spotify. Spotify, Spotify Connect and Soloist are trademarks of Spotify AB. The
Soloist and ffmpeg are downloaded from their official sources and are not redistributed here. The
page shown on the TV belongs to its owner.

## License

[MIT](LICENSE)
