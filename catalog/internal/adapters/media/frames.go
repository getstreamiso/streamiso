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
	piece := make([]byte, min(to-from+1, frameRead))
	n, err := file.ReadAt(piece, from)
	if err != nil && err != io.EOF {
		return nil, err
	}
	piece = piece[:n]
	if scrambled(piece, from) {
		return nil, errors.New("the disc is encrypted there")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, f.Bin, "-hide_banner", "-loglevel", "error",
		"-c:v", "mpeg2video", // a DVD's picture (it reads MPEG-1 too): named, since a short piece is not enough to tell
		"-f", "mpeg", "-i", "pipe:0",
		"-an", "-sn", "-vf", "yadif,thumbnail=60,scale=iw*sar:ih,scale=320:-2,setsar=1",
		"-frames:v", "1", "-c:v", "mjpeg", "-q:v", "5", "-f", "image2pipe", "pipe:1")
	cmd.Stdin = bytes.NewReader(piece)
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

// scrambled says whether more than a third of a piece of a DVD's video, from a place of its image on, is encrypted, as
// on a disc copied with part of its protection: the picture would be noise. (With a quarter of it, a scene still shows,
// with blocks missing.) Each sector is a pack, whose first packet says whether it is encrypted.
func scrambled(piece []byte, from int64) bool {
	video, encrypted := 0, 0
	for at := int((sectorSize - from%sectorSize) % sectorSize); at+sectorSize <= len(piece); at += sectorSize {
		pack := piece[at : at+sectorSize]
		if !bytes.HasPrefix(pack, []byte{0, 0, 1, 0xba}) {
			continue
		}
		packet := pack[14+int(pack[13]&7):] // after the pack's header and its padding
		if !bytes.HasPrefix(packet, []byte{0, 0, 1}) || packet[3]&0xf0 != 0xe0 || packet[6]&0xc0 != 0x80 {
			continue
		}
		video++
		if packet[6]&0x30 != 0 {
			encrypted++
		}
	}
	return encrypted*3 > video
}
