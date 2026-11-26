package meetings

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

// Audio decodes uploaded recordings and encodes slices. The ffmpeg implementation
// is used in production; tests substitute a fake.
type Audio interface {
	// Available reports whether decoding can run on this server.
	Available() bool
	// Decode writes 16 kHz mono signed 16-bit little-endian PCM for one input file
	// whose container was already identified by sniffFormat.
	Decode(ctx context.Context, format, inPath string, w io.Writer) error
	// EncodeM4A returns AAC in an .m4a container, mono, about 32 kbps.
	EncodeM4A(ctx context.Context, pcm []byte, workDir string) ([]byte, error)
	// EncodeM4AFile encodes a whole PCM file (as Decode writes it) to an .m4a file in workDir and returns its path;
	// the caller removes it. Used for providers that take the recording as one file.
	EncodeM4AFile(ctx context.Context, pcmPath, workDir string) (string, error)
}

var errUnsupportedFormat = errors.New("unsupported audio format")

// sniffFormat identifies the containers browsers record or users upload. ffmpeg is
// always given an explicit demuxer so a crafted playlist or concat file is never
// interpreted, and file access is restricted to the local input.
func sniffFormat(head []byte) (string, error) {
	switch {
	case bytes.HasPrefix(head, []byte{0x1A, 0x45, 0xDF, 0xA3}):
		return "matroska", nil // WebM
	case bytes.HasPrefix(head, []byte("OggS")):
		return "ogg", nil
	case len(head) >= 12 && bytes.HasPrefix(head, []byte("RIFF")) && bytes.Equal(head[8:12], []byte("WAVE")):
		return "wav", nil
	case len(head) >= 8 && bytes.Equal(head[4:8], []byte("ftyp")):
		return "mov", nil // MP4 / M4A
	case bytes.HasPrefix(head, []byte("fLaC")):
		return "flac", nil
	case bytes.HasPrefix(head, []byte("ID3")), len(head) >= 2 && head[0] == 0xFF && head[1]&0xE0 == 0xE0:
		return "mp3", nil
	}
	return "", errUnsupportedFormat
}

type FFmpeg struct{ Binary string }

func NewFFmpeg() *FFmpeg {
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		return &FFmpeg{}
	}
	return &FFmpeg{Binary: bin}
}

func (f *FFmpeg) Available() bool { return f != nil && f.Binary != "" }

func (f *FFmpeg) Decode(ctx context.Context, format, inPath string, w io.Writer) error {
	cmd := exec.CommandContext(ctx, f.Binary, "-nostdin", "-v", "error", "-protocol_whitelist", "file",
		"-f", format, "-i", inPath, "-vn", "-f", "s16le", "-ac", "1", "-ar", "16000", "pipe:1")
	cmd.Stdout = w
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("the recording could not be decoded")
	}
	return nil
}

func (f *FFmpeg) EncodeM4AFile(ctx context.Context, pcmPath, workDir string) (string, error) {
	out, err := os.CreateTemp(workDir, "whole-*.m4a")
	if err != nil {
		return "", err
	}
	name := out.Name()
	out.Close()
	cmd := exec.CommandContext(ctx, f.Binary, "-nostdin", "-y", "-v", "error", "-protocol_whitelist", "file",
		"-f", "s16le", "-ar", "16000", "-ac", "1", "-i", pcmPath,
		"-c:a", "aac", "-b:a", "32k", "-f", "mp4", name)
	if err := cmd.Run(); err != nil {
		os.Remove(name)
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errors.New("the recording could not be encoded")
	}
	return filepath.Clean(name), nil
}

func (f *FFmpeg) EncodeM4A(ctx context.Context, pcm []byte, workDir string) ([]byte, error) {
	out, err := os.CreateTemp(workDir, "slice-*.m4a")
	if err != nil {
		return nil, err
	}
	name := out.Name()
	out.Close()
	defer os.Remove(name)
	cmd := exec.CommandContext(ctx, f.Binary, "-nostdin", "-y", "-v", "error",
		"-f", "s16le", "-ar", "16000", "-ac", "1", "-i", "pipe:0",
		"-c:a", "aac", "-b:a", "32k", "-f", "mp4", name)
	cmd.Stdin = bytes.NewReader(pcm)
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("the audio slice could not be encoded")
	}
	return os.ReadFile(filepath.Clean(name))
}
