package httpapi

import (
	"net/http"

	"streamiso/internal/app"
)

// UseAvatars gives the server the avatars' gallery (GET /api/avatars...).
func (s *Server) UseAvatars(avatars *app.Avatars) { s.avatars = avatars }

// avatarURL is the address of an avatar's picture, or nil for none.
func avatarURL(id string) any {
	if id == "" {
		return nil
	}
	return "/api/avatars/" + id + "/image"
}

// handleAvatars is the gallery, by title.
func (s *Server) handleAvatars(w http.ResponseWriter, r *http.Request) {
	out := []any{}
	if s.avatars != nil {
		list, err := s.avatars.List()
		if err != nil {
			answerError(w, err)
			return
		}
		for _, a := range list {
			if s.avatars.Image(a.ID) == "" {
				continue
			}
			out = append(out, map[string]any{"id": a.ID, "name": a.Name, "role": a.Role, "title": a.Title,
				"image": avatarURL(a.ID)})
		}
	}
	writeJSON(w, 200, map[string]any{"avatars": out})
}

func (s *Server) handleAvatarImage(w http.ResponseWriter, r *http.Request) {
	file := ""
	if s.avatars != nil {
		file = s.avatars.Image(r.PathValue("id"))
	}
	if file == "" {
		htmlError(w, 404)
		return
	}
	serveFile(w, r, file, 30*86400, "")
}

// handleMyAvatar sets one's own avatar: {"avatar": id}, or "" for none.
func (s *Server) handleMyAvatar(w http.ResponseWriter, r *http.Request) {
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	id, isText := payload["avatar"].(string)
	if !isText || s.avatars == nil {
		jsonError(w, 400, "invalid_value", "Give the avatar's id, or \"\" for none")
		return
	}
	u, err := s.avatars.Choose(userOf(r), id)
	if err != nil {
		answerError(w, err)
		return
	}
	writeJSON(w, 200, userView(u))
}
