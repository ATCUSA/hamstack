package install

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestAppImageOffset(t *testing.T) {
	h := make([]byte, 64)
	copy(h, "\x7fELF")
	h[4], h[5] = 2, 1                             // 64-bit, little-endian
	binary.LittleEndian.PutUint64(h[0x28:], 1000) // section headers at 1000
	binary.LittleEndian.PutUint16(h[0x3A:], 64)   // 64 bytes each
	binary.LittleEndian.PutUint16(h[0x3C:], 3)    // three of them: the runtime ends at 1192
	img := make([]byte, 1192+8)
	copy(img, h)
	copy(img[1192:], "hsqs")
	p := filepath.Join(t.TempDir(), "x.AppImage")
	if err := os.WriteFile(p, img, 0o644); err != nil {
		t.Fatal(err)
	}
	if off, err := appImageOffset(p); err != nil || off != 1192 {
		t.Errorf("%d %v", off, err)
	}
	copy(img[1192:], "nope")
	_ = os.WriteFile(p, img, 0o644)
	if _, err := appImageOffset(p); err == nil {
		t.Error("no squashfs magic there: refused")
	}
	_ = os.WriteFile(p, []byte("#!/bin/sh\n"), 0o644)
	if _, err := appImageOffset(p); err == nil {
		t.Error("not an ELF file: refused")
	}
}
