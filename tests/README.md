**English** · [Português (Brasil)](README.pt-BR.md)

# Tests

| Level | What | Needs | In CI |
|---|---|---|---|
| 1. Go | fMP4 and `X-Wall`, the clock (no pieces while paused), LRC, cover colors, `.env` and password rules, settings, login lockout and session, refused routes, SSE, suggestions and frame check, Soloist renewal (fake server), the assistant, firewall commands, ffmpeg hash check | nothing | Linux and Windows |
| 2. Front | `tsc`, vitest (audible timeline, color picking, lyrics line, layout per mode and position, password pad), `vite build` with the TV weight budget | Node 22 | yes |
| 3. Container | Starts empty, password in the log, health, PulseAudio inside, `doctor` | Docker | yes (no Soloist) |
| 3b. Executable | `playline serve --no-soloist` serves the page, `health`, `doctor` | nothing | Linux and Windows |
| 4. Real Soloist | Announcement, play/pause/seek on a TV | `SOLOIST_API_KEY` | no |

## Running them

```sh
go vet ./... && go test -race ./...
golangci-lint run
cd web && npm ci && npm run check && npm run build
bash scripts/check-docs.sh
docker build -t playline:dev . && docker run --rm -p 8890:8890 -e PORT=8890 playline:dev playline --no-soloist
```

## Trying it by hand

Run `playline serve --no-soloist` with `PORT=8890` and open `http://localhost:8890` at 1920×1080.
Use only the keyboard (arrows, Enter, Esc as Back) to go through the start screen, the settings
panel and `/admin`. Each change must reach the TV tab in under a second without reloading it.
