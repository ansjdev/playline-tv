#!/bin/sh
# Starts a private PulseAudio inside the container (no sound card needed: Playline creates the
# virtual output "playline" and records it), then runs Playline.
set -eu

mkdir -p "$XDG_RUNTIME_DIR"
chmod 700 "$XDG_RUNTIME_DIR"

if ! pactl info >/dev/null 2>&1; then
  # -n: no default script (it would look for sound cards); load only what Playline needs.
  pulseaudio --daemonize=yes --exit-idle-time=-1 --disallow-exit --log-target=stderr -n \
    --load="module-native-protocol-unix" \
    --load="module-always-sink"
  i=0
  until pactl info >/dev/null 2>&1; do
    i=$((i + 1))
    if [ "$i" -ge 50 ]; then
      echo "PulseAudio não subiu dentro do container" >&2
      exit 1
    fi
    sleep 0.1
  done
fi

exec "$@"
