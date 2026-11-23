package meetings

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Exercises the real ffmpeg adapter when ffmpeg is installed.
func TestFFmpegDecodeEncode(t *testing.T) {
	f := NewFFmpeg()
	if !f.Available() {
		t.Skip("ffmpeg is not installed")
	}
	dir := t.TempDir()
	webm := filepath.Join(dir, "tone.webm")
	if out, err := exec.Command(f.Binary, "-v", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=3", "-c:a", "libopus", webm).CombinedOutput(); err != nil {
		t.Skipf("cannot create a WebM test file: %v %s", err, out)
	}
	head, _ := os.ReadFile(webm)
	format, err := sniffFormat(head[:16])
	if err != nil || format != "matroska" {
		t.Fatalf("%q %v", format, err)
	}
	var pcm bytes.Buffer
	if err := f.Decode(context.Background(), format, webm, &pcm); err != nil {
		t.Fatal(err)
	}
	if samples := pcm.Len() / 2; samples < 2*SampleRate || samples > 4*SampleRate {
		t.Fatalf("expected about 3 s of 16 kHz audio, got %d samples", samples)
	}
	m4a, err := f.EncodeM4A(context.Background(), pcm.Bytes(), dir)
	if err != nil || len(m4a) < 100 || !bytes.Equal(m4a[4:8], []byte("ftyp")) {
		t.Fatalf("not an mp4/m4a container: %v (%d bytes)", err, len(m4a))
	}
	// A playlist is never interpreted, even when it names a local file.
	playlist := filepath.Join(dir, "evil")
	_ = os.WriteFile(playlist, []byte("#EXTM3U\n#EXTINF:1,\nfile:///etc/hosts\n"), 0600)
	if err := f.Decode(context.Background(), "matroska", playlist, &bytes.Buffer{}); err == nil {
		t.Fatal("a non-audio file was decoded")
	}
}
