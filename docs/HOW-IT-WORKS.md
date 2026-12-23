**English** · [Português (Brasil)](HOW-IT-WORKS.pt-BR.md)

# How Playline works

## The flow

```mermaid
flowchart TB
  phone["<b>Phone</b><br/>Spotify app"] --> cloud["<b>Spotify cloud</b><br/>Account and music"]
  cloud --> soloist["<b>Soloist</b><br/>Headless player on the PC"]
  soloist --> capture["<b>Capture</b><br/>Only the Soloist's sound"]
  capture --> clock["<b>Clock + ffmpeg</b><br/>1 s AAC pieces"]
  clock --> server["<b>Playline server</b><br/>/live, /api"]
  lrclib["<b>LRCLIB</b><br/>Synced lyrics"] --> server
  server --> tv["<b>TV page</b><br/>Sound, bar, lyrics"]

  classDef fora fill:#444444,stroke:#878787,color:#EFEFEF
  classDef pc fill:#0F6E56,stroke:#5DCAA5,color:#E1F5EE
  classDef tela fill:#3C3489,stroke:#AFA9EC,color:#EEEDFE
  class phone,cloud,lrclib fora
  class soloist,capture,clock,server pc
  class tv tela
```

1. Someone picks **Playline** in Spotify. The **Soloist** (Spotify's official headless Connect
   device) receives the session and plays.
2. Its sound goes to a virtual output, so nothing comes out of the computer's speakers:
   - **Windows:** a small Rust helper (`capture.exe`, embedded in `playline.exe`) records only the
     Soloist process with WASAPI process loopback.
   - **Linux and Docker:** a PulseAudio/PipeWire null sink called `playline`, recorded with `parec`.
3. The **clock** paces the sound in 10 ms steps and fills gaps with silence, so the TV never
   starves. When the music is paused it sends nothing and the queue drains.
4. **ffmpeg** turns it into numbered 1-second fMP4 pieces (AAC). Each piece carries `X-Wall`, the
   server time at which the Soloist played its first sample, and `X-Wall-Marks` where that jumps.
5. The **TV** asks for the pieces one by one (`/live/seg?n=`) and stays 6 s behind live. A failed
   request asks for the same piece again, so nothing is lost; after a drop longer than 12 s it
   jumps back to live. TVs without Media Source Extensions get `/stream.mp3` instead.
6. The **state** (track, position, pause, volume) comes from the Soloist's local WebSocket and
   reaches the TV through Server-Sent Events. The TV maps what it is playing back to `X-Wall`, so
   the progress bar, the lyrics and the colors follow the sound you hear, not the server.
   The **next song** comes from the Soloist's queue: Playline asks for it (`get_queue`) when a
   phone connects and when the track changes, and the Soloist also sends `queue_changed` on its
   own. Since the TV plays a few seconds behind, right after a change it shows the Soloist's
   current song as "next" until the sound catches up.

## Server and TV

| Server (Go) | TV page (TypeScript, ~9 KB gzip) |
|---|---|
| Runs and renews the Soloist, captures, cuts the sound | Plays the pieces with a 6 s reserve |
| Fetches lyrics from LRCLIB, keeps the last 40 | Asks for the lyrics once per song |
| Picks 3 dark colors from each cover | Fades them with CSS `@property` |
| Draws the Jam QR codes as SVG | Shows an image |
| Checks if a site can be framed, Google suggestions | Start screen, settings panel (loaded on demand) |
| Settings in `settings.json`, pushed by SSE | Applies them as body classes, no reload |
| **Stretch the site**: serves the site on `STRETCH_PORT`, adds `stretch.js` to its pages | Opens the site through that port |

The background is three tiny gradient layers scaled up and moved with `transform` only, on the
GPU; it is frozen with `animation-play-state` whenever the music is not playing. The page refreshes
4 times a second and touches the DOM only for what changed. Once a minute it counts frames for a
second; below 20 fps twice in a row, the background stops moving for good.

`stretch.js` looks, among the first two levels of the site's body, for the largest element placed
with `position: absolute/fixed` and an even `scale()` that fills the window's width or height: the
fixed-size stage. It keeps its size as the base (say 1920×1080), makes it as wide or as tall as the
area's shape asks (never smaller than the base), scales it evenly and centers it. It runs after the
page's own resize handler and again whenever the page moves the stage, and it sends one `resize`
so the page lays its contents out for the new room.

## Play, pause and the reserve

Play and pause from the phone are instant: the state arrives by SSE and the TV calls
`audio.pause()` at once, keeping the reserve. On resume it plays the reserve right away and the new
sound joins after it with no gap. Skipping, seeking and changing tracks are heard after the 6 s
reserve, like the progress bar.

## The Jam and Disconnect

The person connected creates a Jam in their own Spotify. To show its QR code on the TV they scan
"Criou uma Jam? Mostre ela aqui" on the bar (it opens `/jam`) and paste the invite link; the Soloist
also reports the Jam by itself when it can. **Desconectar** (on the bar, in `/admin`, or after the
idle time) pauses, stops the Soloist, deletes the session and clears the Jam, so the next person
can connect.

## Processes and recovery

| Process | What it does | How it comes back |
|---|---|---|
| `playline` (window) | Watches the server | Restarts it with a growing wait (1 to 30 s) |
| `playline serve` | HTTP, SSE, clock, segments, mDNS relay | The window restarts it; in Docker, `restart: unless-stopped` |
| Soloist | Spotify Connect device | Restarted with backoff; renewed from Spotify's link 3 days before it expires |
| Capture (`capture.exe` / `parec`) | Records the sound | Restarted with the Soloist |
| ffmpeg | Cuts the pieces / MP3 | Restarted on its own |
| Watchdog | Playing for 15 s with no sound or no piece | Restarts the chain; after 3 times, ends the server for a fresh start |

On Windows a Job Object, and on Linux the parent-death signal, make every child end with
Playline, even on a crash. The TV page reconnects SSE by itself and reloads when the server version
changes.

## Changing things

- Server: `go test ./...`; run with `go run ./cmd/playline serve --no-soloist` (page and silence,
  no Spotify) and `PORT=8890`.
- Front: `cd web && npm run dev` proxies the API to the server on 8890
  (`PLAYLINE_DEV_BACKEND` to change it). `npm run build` checks the TV weight budget.
- Keep the TV light: no `requestAnimationFrame` (except the fps probe), no timer under 250 ms,
  animate only `transform` and `opacity`.
