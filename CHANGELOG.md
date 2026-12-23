# Changelog

All notable changes to this project are documented here. The format is based on
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project follows
[Semantic Versioning](https://semver.org/).

## [Unreleased]

## [1.2.0] - 2026-12-23

### Added

- **A seguir** (Up next): the player shows the next song in the queue, with its cover, in place of
  the right lyrics column. In a side column it is a card under the lyrics; in One line, a short
  "A SEGUIR song — artist" at the end of the bar. Playline reads it from the Soloist's queue
  (`get_queue` on connect and on each track change, plus `queue_changed`) and keeps it in step
  with the sound the TV is playing. A new **A seguir** setting in `/admin` (On by default) turns it
  off, and the right lyrics column comes back.
- Screenshots of each display style in the README.

### Changed

- **Uma linha** (One line) with the player on the left or right is now a thin rail, only as wide as
  the cover (5.5 rem at the smallest size, it was 14): the cover, a thin progress bar, the song
  standing up on one line ("title · artist") and, at the foot, "A SEGUIR" with the next cover. The
  rail has no room for lyrics, so the TV does not fetch them there and `/admin` hides **Letra**.
  Bottom and top are unchanged.
- A white or black-and-white cover gives a darker background than before: gray colors now stop at
  a lower brightness, while colorful covers keep their color.

### Fixed

- With the player on the left or right, the animated background fills the whole column. It used to
  light only a band in the middle and leave the top and bottom black. In the column, the blobs are
  now sized and moved by the column itself (CSS container units): three tall, slowly turning
  ellipses that blend all the way down. They still move with `transform` only and stay tiny for the
  GPU to scale up. The dark veil at the column's ends is lighter.

## [1.1.0] - 2026-12-23

### Added

- **Esticar o site** (Stretch the site) in `/admin`: a site drawn at a fixed size, like a
  1920×1080 dashboard that scales itself to fit, fills the whole area instead of leaving empty
  bands. Wider areas get more width and taller ones (side bar, portrait TV) more height, with even
  scaling, so nothing is distorted. Playline serves the site on its own port, `STRETCH_PORT`
  (default `PORT`+1), which is a separate origin from the player. It adds a small script to the
  site's pages and never forwards the admin session to the site.
- `playline firewall add` and `playline doctor` include the stretch port.

### Changed

- The Docker image switches to its `playline` user by number (`USER 1000:1000`), so the host can
  tell it does not run as root.

## [1.0.1] - 2026-12-23

### Fixed

- Changing the player's position or mode puts its size back to the minimum. The old size used to
  carry over: a side bar's width became the height of the bottom bar (up to its maximum), and the
  bar's contents grew with it and broke the layout.

## [1.0.0] - 2026-12-23

### Added

- Portable executable for Windows and Linux (`playline`): first-run assistant, everything in
  `playline-data/`, watches itself, closing the window ends everything.
- Docker image (`ghcr.io/ansjdev/playline-tv`) for `linux/amd64`, `linux/arm64` and `linux/arm/v7`.
- Start screen: Google suggestions (sites first), Google results inside the screen, frame check
  before saving.
- `/admin` and the "Ajustes" panel over the player: page, interactive page, position (bottom, top,
  left, right), mode (full, one line, no bar), size, lyrics, Jam, idle release. Numeric password
  with lockout; when not set, one is generated on the first start and kept. Applied live by Server-Sent Events.
- Custom HTML mounted at creation, sandboxed with its own origin.
- Answers only when opened by an IP address or a local name (plus `ALLOWED_HOSTS`), against DNS
  rebinding; the site check never fetches the PC's own addresses.
- `playline doctor`, `playline firewall add|remove|show` (Private network only), `playline health`.
- Automatic Soloist download and renewal from Spotify's official link.
- Server-side lyrics (LRCLIB), cover colors and Jam QR codes; the TV page is ~9 KB of JS (gzip).
- CI on Linux and Windows, release workflow, docs in English and Brazilian Portuguese.

### Fixed

- Play and pause from the phone are instant again (the 6 s reserve only delays skips and seeks).
- Background colors fade once per song instead of flashing back and forth.
- The animated background stops when the music stops.

[Unreleased]: https://github.com/ansjdev/playline-tv/compare/v1.2.0...HEAD
[1.2.0]: https://github.com/ansjdev/playline-tv/compare/v1.1.0...v1.2.0
[1.1.0]: https://github.com/ansjdev/playline-tv/compare/v1.0.1...v1.1.0
[1.0.1]: https://github.com/ansjdev/playline-tv/compare/v1.0.0...v1.0.1
[1.0.0]: https://github.com/ansjdev/playline-tv/releases/tag/v1.0.0
