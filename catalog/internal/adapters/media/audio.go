package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Sound gives the sound of pieces of a DVD's video (each a first and a last byte in the image, read in turn), at
// most seconds of it, mono at rate samples a second (it implements ports.Sound).
func (f *FFmpegFrames) Sound(path string, spans [][2]int64, seconds float64, rate int) ([]int16, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var parts []io.Reader
	for _, s := range spans {
		if s[0] >= 0 && s[1] > s[0] {
			parts = append(parts, io.NewSectionReader(file, s[0], s[1]-s[0]+1))
		}
	}
	if len(parts) == 0 {
		return nil, errors.New("no video there")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, f.Bin, "-hide_banner", "-loglevel", "error", "-f", "mpeg", "-i", "pipe:0",
		"-vn", "-sn", "-t", strconv.FormatFloat(seconds, 'f', 1, 64), "-ac", "1", "-ar", strconv.Itoa(rate),
		"-c:a", "pcm_s16le", "-f", "s16le", "pipe:1")
	cmd.Stdin = io.MultiReader(parts...)
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	if err := cmd.Run(); err != nil && out.Len() == 0 {
		return nil, fmt.Errorf("ffmpeg: %v: %s", err, strings.TrimSpace(errs.String()))
	}
	pcm := make([]int16, out.Len()/2)
	_ = binary.Read(bytes.NewReader(out.Bytes()[:len(pcm)*2]), binary.LittleEndian, pcm)
	if len(pcm) == 0 {
		return nil, errors.New("ffmpeg found no sound")
	}
	return pcm, nil
}
