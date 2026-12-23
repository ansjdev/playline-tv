**English** · [Português (Brasil)](CONTRIBUTING.pt-BR.md)

# Contributing

Thanks for helping! Playline has two rules that come before everything else:

1. **The TV is weak.** The TV page must stay light: 25 KB of JS and 8 KB of CSS (gzip), no
   `requestAnimationFrame` outside the fps probe, no timer under 250 ms, animate only `transform`
   and `opacity`. `npm run build` fails when the budget is exceeded.
2. **Everything works with the remote.** Arrows, OK and Back only. Big text, visible focus.

## Setup

```sh
git clone https://github.com/ansjdev/playline-tv && cd playline-tv
cd web && npm ci && npm run build && cd ..
go run ./cmd/playline serve --no-soloist     # page and silence on PORT (8080), no Spotify
```

With a Soloist key in `playline-data/playline.env` you can run the real thing with
`go run ./cmd/playline`. For the front with hot reload: `cd web && npm run dev` (it proxies the API
to `http://localhost:8890`).

On Windows the capture helper must be next to the Go code before building `playline.exe`:
`cargo build --release --manifest-path capture/Cargo.toml` and copy `capture.exe` to
`internal/audio/winhelper/` (CI does this).

## Before a pull request

- `go vet ./...`, `golangci-lint run`, `go test ./...`
- `cd web && npm run check && npm run build`
- `bash scripts/check-docs.sh`
- `CHANGELOG.md` under **Unreleased**, docs in **both** languages.
- Never commit keys, passwords, `.env` files or personal links.

## Style

- Go: standard library first, small packages, errors in Portuguese when the user sees them.
- TypeScript: no framework, no runtime dependency on the TV page.
- User-facing text (TV, `/admin`, terminal) is Brazilian Portuguese; code, comments and commit
  messages are English. Docs are mirrored in English and Portuguese.
