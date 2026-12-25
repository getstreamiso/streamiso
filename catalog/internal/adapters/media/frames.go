package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

// FFmpegFrames takes stills with ffmpeg (it implements ports.Frames). The image the catalog ships builds an ffmpeg
// that only reads MPEG program streams and writes JPEG: the piece of a DVD's video goes to it on its standard input.
type FFmpegFrames struct{ Bin string }

// NewFrames finds ffmpeg; nil when it is not installed (then no thumbnails are made).
func NewFrames() *FFmpegFrames {
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil
	}
	return &FFmpegFrames{Bin: bin}
}

// frameRead is how much of a chapter is read for its still: some seconds of DVD video.
const frameRead = 8 << 20

// Frame picks, among the first two seconds of the piece, the frame most like the others (not a flash), in the
// picture's own proportions, 320 pixels wide.
func (f *FFmpegFrames) Frame(path string, from, to int64) ([]byte, error) {
	if from < 0 || to <= from {
		return nil, errors.New("no video there")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, f.Bin, "-hide_banner", "-loglevel", "error", "-f", "mpeg", "-i", "pipe:0",
		"-an", "-sn", "-vf", "yadif,thumbnail=60,scale=iw*sar:ih,scale=320:-2,setsar=1",
		"-frames:v", "1", "-c:v", "mjpeg", "-q:v", "5", "-f", "image2pipe", "pipe:1")
	cmd.Stdin = io.NewSectionReader(file, from, min(to-from+1, frameRead))
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ffmpeg: %v: %s", err, strings.TrimSpace(errs.String()))
	}
	if out.Len() == 0 {
		return nil, errors.New("ffmpeg found no picture")
	}
	return out.Bytes(), nil
}
