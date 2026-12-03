package audio

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMeasurePipeWire(t *testing.T) {
	dir := t.TempDir()
	// Like pw-record: writes a WAV to the file named last and runs until interrupted. Two stereo frames, left 16384.
	script := "#!/bin/sh\nfor f; do :; done\ntrap 'exit 1' INT\n" +
		`printf 'RIFF\0\0\0\0WAVEfmt \0\0\0\0data\0\0\0\0\000\100\000\000\000\100\000\000' > "$f"` + "\nwhile :; do sleep 0.1; done\n"
	if err := os.WriteFile(filepath.Join(dir, "pw-record"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	l, err := MeasurePipeWire("alsa_input.usb-codec", 1)
	if err != nil || l.Samples != 2 || l.Peak > -6 || l.Peak < -6.1 {
		t.Fatalf("%+v %v", l, err)
	}
}
