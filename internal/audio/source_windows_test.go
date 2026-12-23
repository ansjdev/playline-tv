//go:build windows

package audio

import "testing"

func TestPickDevice(t *testing.T) {
	list := ParseDevices("{a}\tAlto-falantes (Realtek)\tpadrao\r\n{b}\tSpeakers (Steam Streaming Speakers)\t\r\n{c}\tCABLE Input (VB-Audio)\t\r\n")
	if len(list) != 3 || !list[0].Default {
		t.Fatalf("parse: %+v", list)
	}
	if d, ok := PickDevice(list, "auto"); !ok || d.ID != "{b}" {
		t.Fatalf("auto picked %+v %v", d, ok)
	}
	if _, ok := PickDevice(list, "padrao"); ok {
		t.Fatal("padrao must use the PC speakers")
	}
	if d, ok := PickDevice(list, "cable input (vb-audio)"); !ok || d.ID != "{c}" {
		t.Fatalf("by name: %+v", d)
	}
	if _, ok := PickDevice(ParseDevices("{a}\tAlto-falantes\tpadrao\n"), "auto"); ok {
		t.Fatal("no virtual output: should fall back to the speakers")
	}
}
