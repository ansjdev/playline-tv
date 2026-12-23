//go:build linux

package audio

import "testing"

func TestHasSink(t *testing.T) {
	list := "0\talsa_output.pci\tmodule-alsa-card.c\ts16le 2ch 44100Hz\tSUSPENDED\n1\tplayline\tmodule-null-sink.c\ts16le 2ch 44100Hz\tIDLE\n"
	if !HasSink(list, "playline") || HasSink(list, "play") || HasSink("", "playline") {
		t.Fatal("HasSink wrong")
	}
}
