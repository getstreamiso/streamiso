package playerapi

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

// Bluray reads Blu-ray images through the player, which has libbluray and a full ffmpeg: their titles (as the
// layout a DVD's IFO files give), stills and the sound of them. It implements ports.DVDMenus, ports.Frames and
// ports.Sound.
type Bluray struct {
	api   *HLS
	slow  *http.Client // for the sound, which takes the player minutes to read
	mu    sync.Mutex
	cache map[string]*domain.DVDLayout
}

func NewBluray(playerURL string, adminPassword func() string) *Bluray {
	api := New("", playerURL, adminPassword)
	api.client = &http.Client{Timeout: 30 * time.Second}
	return &Bluray{api: api, slow: &http.Client{Timeout: 16 * time.Minute}, cache: map[string]*domain.DVDLayout{}}
}

// playlistSpan is the room a playlist has in the numbers of a chapter's span: a Blu-ray's spans are its playlist
// times this, plus milliseconds (a DVD's are bytes of the image). A day in milliseconds fits.
const playlistSpan = 1_000_000_000

// Layout reads a Blu-ray's titles. The error is a ports.Unavailable when the player is away.
func (b *Bluray) Layout(path string) (*domain.DVDLayout, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	key := fmt.Sprintf("%s|%d|%d", path, st.Size(), st.ModTime().UnixNano())
	b.mu.Lock()
	defer b.mu.Unlock()
	if l, ok := b.cache[key]; ok {
		return l, nil
	}
	data, status, err := b.get(b.api.client, "/api/bluray?path="+url.QueryEscape(path))
	if err != nil {
		return nil, &ports.Unavailable{Msg: err.Error()}
	}
	if status != 200 {
		return nil, fmt.Errorf("the player answered %d for the Blu-ray", status)
	}
	l, err := parseBluray(data)
	if err != nil {
		return nil, err
	}
	b.cache[key] = l
	return l, nil
}

func parseBluray(data []byte) (*domain.DVDLayout, error) {
	var v struct {
		Titles []struct {
			Playlist  int64                `json:"playlist"`
			Duration  float64              `json:"duration"`
			Angles    int                  `json:"angles"`
			Clips     int                  `json:"clips"`
			Chapters  []float64            `json:"chapters"`
			Video     domain.DVDVideo      `json:"video"`
			Audio     []domain.DVDAudio    `json:"audio"`
			Subtitles []domain.DVDSubtitle `json:"subtitles"`
		} `json:"titles"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, err
	}
	if len(v.Titles) == 0 {
		return nil, errors.New("no titles")
	}
	l := &domain.DVDLayout{Bluray: true, Sets: map[int]domain.DVDSet{}}
	for i, t := range v.Titles {
		n := i + 1 // each title has its own picture and sound: a set of its own
		out := domain.DVDTitle{N: n, Set: n, Angles: max(t.Angles, 1), Duration: t.Duration, Chapters: t.Chapters, Clips: t.Clips}
		for k, at := range t.Chapters {
			end := t.Duration
			if k+1 < len(t.Chapters) {
				end = t.Chapters[k+1]
			}
			base := t.Playlist * playlistSpan
			out.Spans = append(out.Spans, [2]int64{base + int64(at*1000), base + int64(end*1000)})
		}
		for k := range t.Audio {
			t.Audio[k].Lang = domain.ShortLang(t.Audio[k].Lang)
		}
		for k := range t.Subtitles {
			t.Subtitles[k].Lang = domain.ShortLang(t.Subtitles[k].Lang)
		}
		l.Titles = append(l.Titles, out)
		l.TitleSets = append(l.TitleSets, n)
		l.Sets[n] = domain.DVDSet{Video: t.Video, Audio: t.Audio, Subtitles: t.Subtitles}
	}
	return l, nil
}

// Frame takes a still from a span of a Blu-ray's title (see playlistSpan).
func (b *Bluray) Frame(path string, from, _ int64) ([]byte, error) {
	at := strconv.FormatFloat(float64(from%playlistSpan)/1000, 'f', 3, 64)
	data, status, err := b.get(b.api.client, fmt.Sprintf("/api/bluray/still?path=%s&playlist=%d&at=%s", url.QueryEscape(path), from/playlistSpan, at))
	if err != nil {
		return nil, err
	}
	if status != 200 || len(data) == 0 {
		return nil, fmt.Errorf("the player made no still (%d)", status)
	}
	return data, nil
}

// Sound gives the sound of spans of a Blu-ray's title, one after the other in it (see playlistSpan): at most seconds
// from where the first starts. The error is a ports.Unavailable when the player is away.
func (b *Bluray) Sound(path string, spans [][2]int64, seconds float64, rate int) ([]int16, error) {
	if len(spans) == 0 {
		return nil, errors.New("no sound there")
	}
	from := spans[0][0]
	at := strconv.FormatFloat(float64(from%playlistSpan)/1000, 'f', 3, 64)
	data, status, err := b.get(b.slow, fmt.Sprintf("/api/bluray/sound?path=%s&playlist=%d&at=%s&seconds=%.1f&rate=%d",
		url.QueryEscape(path), from/playlistSpan, at, seconds, rate))
	if err != nil {
		return nil, &ports.Unavailable{Msg: err.Error()}
	}
	if status == 404 && strings.Contains(string(data), "nothing there") {
		return nil, errors.New("the player found no sound")
	}
	if status != 200 || len(data) < 2 { // an older player, or one starting: asked again another time
		return nil, &ports.Unavailable{Msg: fmt.Sprintf("the player answered %d for the sound", status)}
	}
	pcm := make([]int16, len(data)/2)
	for i := range pcm {
		pcm[i] = int16(binary.LittleEndian.Uint16(data[2*i:]))
	}
	return pcm, nil
}

// get is an admin call whose answer is not a small JSON object.
func (b *Bluray) get(client *http.Client, path string) ([]byte, int, error) {
	b.api.mu.Lock()
	if b.api.password() == "" {
		b.api.mu.Unlock()
		return nil, 0, errors.New("no admin password for the player yet")
	}
	_, _, err := b.api.call("GET", "/api/log", nil) // logs in, again if the player restarted
	token := b.api.token
	b.api.mu.Unlock()
	if err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequest("GET", strings.TrimRight(b.api.playerURL, "/")+path, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	return data, resp.StatusCode, err
}
