package audio

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

// MeasurePipeWire is Measure for a card a sound server holds, which ALSA's sharing layer then cannot open: it records
// PipeWire's source node. The level is after PipeWire's own volume for that input.
func MeasurePipeWire(node string, seconds int) (Level, error) {
	dir, err := os.MkdirTemp("", "hamstack-level-")
	if err != nil {
		return Level{}, err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "rx.wav")
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(seconds)*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "pw-record", "--target", node, "--rate", "12000", "--channels", "2", "--format", "s16", file)
	// pw-record has no duration: it records until interrupted, which also lets it finish the file.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGINT) }
	cmd.WaitDelay = 3 * time.Second
	var errBuf limitedBuffer
	cmd.Stderr = &errBuf
	runErr := cmd.Run()
	b, _ := os.ReadFile(file)
	if _, pcm, ok := bytes.Cut(b, []byte("data")); ok && len(pcm) > 4 {
		if l := levelOf(bytes.NewReader(pcm[4:]), 2); l.Samples > 0 { // after the chunk's length
			return l, nil
		}
	}
	return Level{}, fmt.Errorf("could not record from PipeWire's %s: %v %s", node, runErr, errBuf.b)
}
