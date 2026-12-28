package httpapi

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"streamiso/internal/compat"
	"streamiso/internal/domain"
)

// The settings screen: administrators only.

// UsePlayerEncoder gives the server how to read what the player found of the graphics chip, and what encodes now.
func (s *Server) UsePlayerEncoder(read func() (gpu, inUse string)) { s.playerEncoder = read }

// settingsView is the settings, the choices of those with a list, and what the player encodes the video with.
func (s *Server) settingsView(v domain.Settings) map[string]any {
	gpu, inUse := "", ""
	if s.playerEncoder != nil {
		gpu, inUse = s.playerEncoder()
	}
	return map[string]any{
		"settings": v,
		"encoder":  map[string]any{"gpu": gpu, "in_use": inUse},
		"choices": map[string]any{"h264_profile": domain.H264Profiles, "video_encoder": domain.VideoEncoders, "deinterlace": domain.DeinterlaceModes,
			"library_kind": domain.LibraryKinds, "library_icon": domain.LibraryIcons,
			"source_order": domain.SourceChoices, "tvdb_episode_order": domain.TVDBEpisodeOrders},
	}
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.settingsView(s.settings.Get()))
}

// handleSettingsUpdate changes the settings the body names; the others stay.
func (s *Server) handleSettingsUpdate(w http.ResponseWriter, r *http.Request) {
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	if payload == nil {
		jsonError(w, 400, "invalid_json", "Invalid JSON")
		return
	}
	cur, err := s.settings.Update(compat.MarshalJSON(payload, ""))
	if err != nil {
		answerError(w, err)
		return
	}
	s.record(r, domain.ActivitySettings, nil, "")
	writeJSON(w, 200, s.settingsView(cur))
}

// handleJellyfinTest checks a Jellyfin server's address before it is saved: {"url"} gives {"name", "version"}.
func (s *Server) handleJellyfinTest(w http.ResponseWriter, r *http.Request) {
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	name, version, err := s.accounts.TestJellyfin(str(payload, "url"))
	if err != nil {
		answerError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"name": name, "version": version})
}

// maxFolders is the most subfolders one answer of /api/folders lists.
const maxFolders = 2000

// handleFolders lists the subfolders of ?path= (the media root when it is missing), for choosing a library's
// folders: {"root", "path", "parent", "folders": [{"name", "path"}], "more"}. Only folders inside the media
// root are listed, also through links; hidden ones (".name") are left out.
func (s *Server) handleFolders(w http.ResponseWriter, r *http.Request) {
	root := s.cfg.MediaRoot
	p := r.URL.Query().Get("path")
	if p == "" {
		p = root
	}
	p = path.Clean(strings.ReplaceAll(p, "\\", "/"))
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		jsonErrorParams(w, 404, "folder_not_found", "No such folder: "+root, map[string]any{"folder": root})
		return
	}
	outside := func() {
		jsonErrorParams(w, 400, "folder_outside_media", "Not inside "+root+": "+p, map[string]any{"folder": p, "root": root})
	}
	if !strings.HasPrefix(p, "/") || !domain.InFolder(root, p) {
		outside()
		return
	}
	if st, err := os.Stat(p); err != nil || !st.IsDir() {
		jsonErrorParams(w, 404, "folder_not_found", "No such folder: "+p, map[string]any{"folder": p})
		return
	}
	if !s.inRoot(realRoot, p) {
		outside()
		return
	}
	entries, err := os.ReadDir(p)
	if err != nil {
		jsonErrorParams(w, 404, "folder_not_found", "No such folder: "+p, map[string]any{"folder": p})
		return
	}
	folders := []map[string]string{}
	more := false
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		full := path.Join(p, name)
		if e.Type()&os.ModeSymlink != 0 {
			if st, err := os.Stat(full); err != nil || !st.IsDir() || !s.inRoot(realRoot, full) {
				continue
			}
		} else if !e.IsDir() {
			continue
		}
		if len(folders) == maxFolders {
			more = true
			break
		}
		folders = append(folders, map[string]string{"name": name, "path": full})
	}
	sort.SliceStable(folders, func(i, j int) bool {
		a, b := strings.ToLower(folders[i]["name"]), strings.ToLower(folders[j]["name"])
		if a != b {
			return a < b
		}
		return folders[i]["name"] < folders[j]["name"]
	})
	parent := ""
	if p != root {
		parent = path.Dir(p)
	}
	writeJSON(w, 200, map[string]any{"root": root, "path": p, "parent": parent, "folders": folders, "more": more})
}

// inRoot tells whether the folder p, once its links are followed, is still inside the media root.
func (s *Server) inRoot(realRoot, p string) bool {
	real, err := filepath.EvalSymlinks(p)
	return err == nil && domain.InFolder(filepath.ToSlash(realRoot), filepath.ToSlash(real))
}
