# Windows capture helper (build output)

`capture.exe` is copied here before building the Windows executable, and `go:embed` puts it
inside `playline.exe`. It is built from [`capture/`](../../../capture) and never committed:

```sh
cargo build --release --manifest-path capture/Cargo.toml
cp capture/target/release/capture.exe internal/audio/winhelper/
```

CI and the release workflow do this automatically.
