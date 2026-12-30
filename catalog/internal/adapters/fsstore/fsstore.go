// Package fsstore keeps the catalog's files: meta/<id>.json (what the lookups found), the covers, and the state
// files the player container watches (a session's own, and the settings of all). It implements ports.Metadata,
// Covers, PlayerState and PlayerSettings. The user's own data
// (the edits, where each disc was left) is in the database (sqlitestore).
package fsstore

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"streamiso/internal/compat"
	"streamiso/internal/config"
	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

type Store struct {
	cfg config.Config

	metaMu sync.Mutex
	meta   map[string]metaFile // the meta files read, by disc id
}

func New(cfg config.Config) *Store { return &Store{cfg: cfg, meta: map[string]metaFile{}} }

// writeFile replaces a file atomically (other readers never see half of it).
func writeFile(path string, value []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp") // its own: two may write at once
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp) // when it did not get to its place
	_, err = f.Write(value)
	if closed := f.Close(); err == nil {
		err = closed
	}
	if err == nil {
		err = os.Chmod(tmp, 0o644)
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func readJSONObject(path string) (map[string]any, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	v, err := compat.DecodeJSON(data)
	if err != nil {
		return nil, false
	}
	m, ok := v.(map[string]any)
	return m, ok
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

// ---------------------------------------------------------------------------------- meta/<id>.json

// Metadata is the ports.Metadata of this store.
func (s *Store) Metadata() *Metadata { return (*Metadata)(s) }

type Metadata Store

func (m *Metadata) path(id string) string { return filepath.Join(m.cfg.MetaDir, id+".json") }

func (m *Metadata) Read(id string) map[string]any {
	st, err := os.Stat(m.path(id))
	if err != nil {
		return map[string]any{}
	}
	m.metaMu.Lock()
	kept, ok := m.meta[id]
	m.metaMu.Unlock()
	if !ok || !kept.is(st) {
		v, ok := readJSONObject(m.path(id))
		if !ok {
			return map[string]any{}
		}
		kept = metaFile{st: st, value: v}
		m.metaMu.Lock()
		m.meta[id] = kept
		m.metaMu.Unlock()
	}
	return copyJSON(kept.value).(map[string]any)
}

// metaFile is a meta file as it was read. The list of discs reads all of them each time: one that has not changed
// since is not read from the disk nor parsed again.
type metaFile struct {
	st    os.FileInfo
	value map[string]any
}

// is says whether st is still the file read. A file is replaced, never written over, so a new one is another file.
func (f metaFile) is(st os.FileInfo) bool {
	return os.SameFile(f.st, st) && f.st.Size() == st.Size() && f.st.ModTime().Equal(st.ModTime())
}

// copyJSON copies a JSON value whole: who reads a meta file may change what they get.
func copyJSON(v any) any {
	switch v := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			out[k] = copyJSON(x)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = copyJSON(x)
		}
		return out
	}
	return v
}

func (m *Metadata) Store(id string, meta map[string]any) error {
	if err := os.MkdirAll(m.cfg.MetaDir, 0o755); err != nil {
		return err
	}
	return writeFile(m.path(id), compat.MarshalJSON(meta, ""))
}

func (m *Metadata) Has(id string) bool {
	_, err := os.Stat(m.path(id))
	return err == nil
}

// ---------------------------------------------------------------------------------- state file

// Session is the ports.PlayerState of the player's session n (from 1): the files of STATE_DIR/<n>/, and what the
// player writes for it in the player-info volume's <n>/.
func (s *Store) Session(n int) *State {
	id := strconv.Itoa(n)
	return &State{dir: filepath.Join(s.cfg.StateDir, id), info: filepath.Join(s.cfg.PlayerInfoDir, id)}
}

type State struct{ dir, info string }

// Write writes what to open on the file "current"'s first line, then each option on a line of its own.
func (st *State) Write(value string, options ...string) error {
	return writeFile(filepath.Join(st.dir, "current"), []byte(strings.Join(append([]string{value}, options...), "\n")))
}

func (st *State) Read() string {
	data, err := os.ReadFile(filepath.Join(st.dir, "current"))
	if err != nil {
		return ""
	}
	first, _, _ := strings.Cut(string(data), "\n")
	return compat.Strip(first)
}

// Has says whether what is open was opened with option: one of the lines after the first.
func (st *State) Has(option string) bool {
	data, err := os.ReadFile(filepath.Join(st.dir, "current"))
	return err == nil && slices.Contains(strings.Split(string(data), "\n")[1:], option)
}

// BlurayTracks reads bluray-tracks.json, which the player's launcher writes to the player-info volume when it
// opens a Blu-ray: {"iso": path, "audio": [codes], "subtitles": [codes]}. ok is false if it is about another disc.
func (st *State) BlurayTracks(iso string) (audio, subtitles []string, ok bool) {
	data, err := os.ReadFile(filepath.Join(st.info, "bluray-tracks.json"))
	if err != nil {
		return nil, nil, false
	}
	var v struct {
		ISO       string   `json:"iso"`
		Audio     []string `json:"audio"`
		Subtitles []string `json:"subtitles"`
	}
	if json.Unmarshal(data, &v) != nil || v.ISO != iso {
		return nil, nil, false
	}
	return v.Audio, v.Subtitles, true
}

// Encoder reads encoder.json, which the player writes to the player-info volume. gpu is the graphics chip: "ok",
// "failed", "none" (the container has no device) or "off" (the settings say the CPU). inUse is what the last disc's
// video was encoded on: "gpu", "cpu" or "" for none yet. Both are "" with a player that does not write it.
func (s *Store) Encoder() (gpu, inUse string) {
	data, err := os.ReadFile(filepath.Join(s.cfg.PlayerInfoDir, "encoder.json"))
	if err != nil {
		return "", ""
	}
	var v struct {
		GPU   string `json:"gpu"`
		InUse string `json:"in_use"`
	}
	if json.Unmarshal(data, &v) != nil {
		return "", ""
	}
	return v.GPU, v.InUse
}

// PlayerSettings is the ports.PlayerSettings of this store: STATE_DIR/settings.json, for every session.
func (s *Store) PlayerSettings() *PlayerSettings { return (*PlayerSettings)(s) }

type PlayerSettings Store

// WriteSettings writes settings.json, for the player.
func (ps *PlayerSettings) WriteSettings(v map[string]any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(ps.cfg.StateDir, "settings.json"), append(data, '\n'))
}

// Signal writes "<sequence> <command>" to the file "command" next to "current". The sequence (the time
// in nanoseconds) makes each request new, so the player runs it once even if the same command repeats.
func (st *State) Signal(command string) error {
	path := filepath.Join(st.dir, "command")
	return writeFile(path, []byte(strconv.FormatInt(time.Now().UnixNano(), 10)+" "+command+"\n"))
}

// ---------------------------------------------------------------------------------- covers

// Covers is the ports.Covers of this store.
func (s *Store) Covers() *Covers { return (*Covers)(s) }

type Covers Store

var customExts = []string{".jpg", ".png", ".webp"}

func (c *Covers) Custom(fp string) string {
	for _, ext := range customExts {
		if p := filepath.Join(c.cfg.CustomCoverDir, fp+ext); isFile(p) {
			return p
		}
	}
	return ""
}

func (c *Covers) SaveCustom(fp, ext string, data []byte) error {
	if err := os.MkdirAll(c.cfg.CustomCoverDir, 0o755); err != nil {
		return err
	}
	// the new one whole first: with the disk full, the cover of before stays
	if err := writeFile(filepath.Join(c.cfg.CustomCoverDir, fp+ext), data); err != nil {
		return err
	}
	for _, e := range customExts {
		if e != ext {
			_ = os.Remove(filepath.Join(c.cfg.CustomCoverDir, fp+e))
		}
	}
	return nil
}

func (c *Covers) DeleteCustom(fp string) {
	for _, e := range customExts {
		_ = os.Remove(filepath.Join(c.cfg.CustomCoverDir, fp+e))
	}
}

func (c *Covers) downloadedPath(id string) string { return filepath.Join(c.cfg.CoverDir, id+".jpg") }

func (c *Covers) Downloaded(id string) string {
	if p := c.downloadedPath(id); isFile(p) {
		return p
	}
	return ""
}

func (c *Covers) SaveDownloaded(id string, data []byte) error {
	if err := os.MkdirAll(c.cfg.CoverDir, 0o755); err != nil {
		return err
	}
	tmp := c.downloadedPath(id) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, c.downloadedPath(id))
}

// The other images of a disc, next to its downloaded cover: <id>.<name>.jpg or .png (a logo keeps its
// transparency).
var artExts = []string{".jpg", ".png"}

func (c *Covers) Art(id, name string) string {
	for _, ext := range artExts {
		if p := filepath.Join(c.cfg.CoverDir, id+"."+name+ext); isFile(p) {
			return p
		}
	}
	return ""
}

func (c *Covers) SaveArt(id, name string, data []byte) error {
	for _, ext := range artExts {
		_ = os.Remove(filepath.Join(c.cfg.CoverDir, id+"."+name+ext))
	}
	if data == nil {
		return nil
	}
	ext := ".jpg"
	if domain.SniffImage(data) == ".png" {
		ext = ".png"
	}
	if err := os.MkdirAll(c.cfg.CoverDir, 0o755); err != nil {
		return err
	}
	p := filepath.Join(c.cfg.CoverDir, id+"."+name+ext)
	if err := os.WriteFile(p+".tmp", data, 0o644); err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}

// ArtFiles are the downloaded covers and images (ports.ArtFiles); a file being written (*.tmp) is not one.
func (c *Covers) ArtFiles() ([]ports.ArtFile, error) {
	entries, err := os.ReadDir(c.cfg.CoverDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []ports.ArtFile
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		n := e.Name()
		p := filepath.Join(c.cfg.CoverDir, n)
		if strings.HasSuffix(n, ".tmp") {
			continue
		}
		base := strings.TrimSuffix(n, filepath.Ext(n))
		id, name, _ := strings.Cut(base, ".")
		out = append(out, ports.NewArtFile(id, name, p, info.Size()))
	}
	return out, nil
}

// RemoveArtFile deletes one of the ArtFiles.
func (c *Covers) RemoveArtFile(f ports.ArtFile) error {
	if filepath.Dir(f.Path()) != filepath.Clean(c.cfg.CoverDir) {
		return errors.New("not a downloaded image")
	}
	return os.Remove(f.Path())
}

// Version changes whenever the cover changes, so a browser does not show a stale one.
func (c *Covers) Version(d *domain.Disc) int64 {
	p := c.Custom(d.FP)
	if p == "" {
		p = d.UserCover
	}
	if p == "" {
		p = c.downloadedPath(d.ID)
	}
	st, err := os.Stat(p)
	if err != nil {
		return 0
	}
	return st.ModTime().Unix()
}
