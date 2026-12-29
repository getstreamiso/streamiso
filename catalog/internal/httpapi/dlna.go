package httpapi

// DLNA's addresses (see adapters/dlna and app/dlna.go): the description and control of the media server, a disc's
// cover, and a disc's live stream. A TV's player has no login, so they answer only addresses of a home network,
// and only while the settings name the account DLNA browses as.

import (
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"streamiso/internal/adapters/discovery"
	"streamiso/internal/adapters/dlna"
	"streamiso/internal/app"
	"streamiso/internal/config"
	"streamiso/internal/domain"
)

// UseDLNA turns the DLNA addresses on (they still answer only while the settings name an account).
func (s *Server) UseDLNA(p *app.DLNAPlayer) { s.dlnaPlayer = p }

// DLNAUser is the account DLNA browses as, or nil while DLNA is off.
func (s *Server) DLNAUser() *domain.User {
	id := s.settings.Get().DLNAUser
	if id == 0 || s.dlnaPlayer == nil {
		return nil
	}
	return s.accounts.User(id)
}

// DLNADevice is who the server says it is to DLNA.
func (s *Server) DLNADevice() dlna.Device {
	name := s.settings.Get().ServerName
	if name == "" {
		name = domain.DefaultServerName
	}
	return dlna.Device{UUID: dlnaUUID(s.accounts.ServerID()), Name: name, Version: config.Version}
}

// dlnaUUID is a UUID made of the server's id (the same at every start), as UPnP wants one.
func dlnaUUID(id string) string {
	h := strings.Map(func(r rune) rune {
		if strings.ContainsRune("0123456789abcdef", r) {
			return r
		}
		return -1
	}, strings.ToLower(id))
	h = (h + strings.Repeat("0", 32))[:32]
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// dlnaTree adapts the app's tree for the UPnP server.
type dlnaTree struct{ t *app.DLNATree }

func (t dlnaTree) conv(o app.DLNAObject) dlna.Object {
	out := dlna.Object{ID: o.ID, Parent: o.Parent, Title: o.Title, Container: o.Folder, Count: o.Count, Class: o.Class,
		Duration: o.Duration, Year: o.Year, Synopsis: o.Synopsis}
	if o.Disc != nil {
		out.Play = "/dlna/play/" + o.Disc.ID + ".ts"
		out.Cover = "/dlna/cover/" + o.Disc.ID
	}
	return out
}

func (t dlnaTree) Object(id string) (dlna.Object, bool) {
	o, ok := t.t.Object(id)
	return t.conv(o), ok
}

func (t dlnaTree) Children(id string) []dlna.Object {
	list := t.t.Children(id)
	out := make([]dlna.Object, len(list))
	for i, o := range list {
		out[i] = t.conv(o)
	}
	return out
}

func (s *Server) handleDLNA(mux *http.ServeMux) {
	// the tree, made again after 10 s: a TV browsing asks for it several times a second
	var mu sync.Mutex
	var cached *app.DLNATree
	var cachedFor int64
	var cachedAt time.Time
	tree := func() *app.DLNATree {
		u := s.DLNAUser()
		if u == nil {
			return nil
		}
		mu.Lock()
		defer mu.Unlock()
		if cached == nil || cachedFor != u.ID || time.Since(cachedAt) > 10*time.Second {
			cached, cachedFor, cachedAt = s.library.DLNATree(u), u.ID, time.Now()
		}
		return cached
	}
	srv := &dlna.Server{
		Tree: func() dlna.Tree {
			if t := tree(); t != nil {
				return dlnaTree{t}
			}
			return nil
		},
		Device: s.DLNADevice,
		UpdateID: func() uint32 {
			if t := tree(); t != nil {
				return t.UpdateID
			}
			return 0
		},
	}
	home := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !homeAddress(r.RemoteAddr) || proxied(r) || fromPage(r) {
				htmlError(w, 403)
				return
			}
			h(w, r)
		}
	}
	inner := http.NewServeMux()
	srv.Handle(inner)
	inner.HandleFunc("GET /dlna/cover/{id}", s.handleDLNACover)
	inner.HandleFunc("GET /dlna/play/{file}", s.handleDLNAPlay) // HEAD too
	mux.Handle("/dlna/", home(inner.ServeHTTP))
}

// proxied: a request that came through a reverse proxy, whose own address is the home network's: it may come
// from anywhere. A TV asks by the IP address SSDP gave it, never by a name, and through no proxy.
func proxied(r *http.Request) bool {
	for _, h := range []string{"X-Forwarded-For", "X-Forwarded-Host", "X-Real-Ip", "Forwarded"} {
		if r.Header.Get(h) != "" {
			return true
		}
	}
	_, err := netip.ParseAddr(HostName(r.Host))
	return err != nil
}

// fromPage: a request a web page of another site made, in a browser at home. A TV's player says neither of these.
func fromPage(r *http.Request) bool {
	site := r.Header.Get("Sec-Fetch-Site")
	return foreign(r) || (site != "" && site != "same-origin" && site != "none")
}

// homeAddress: a request from an address of a home network (see discovery.Home).
func homeAddress(remote string) bool {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	a, err := netip.ParseAddr(host)
	return err == nil && discovery.Home(a)
}

// dlnaDisc is the disc of a DLNA address that the DLNA account may see, or nil (answered 404).
func (s *Server) dlnaDisc(w http.ResponseWriter, id string) (*domain.Disc, *domain.User) {
	u := s.DLNAUser()
	var d *domain.Disc
	if u != nil {
		d = s.catalog.Disc(id)
	}
	if d == nil || d.Kind == "cd" || !s.library.Visible(u, d) {
		htmlError(w, 404)
		return nil, nil
	}
	return d, u
}

func (s *Server) handleDLNACover(w http.ResponseWriter, r *http.Request) {
	d, _ := s.dlnaDisc(w, r.PathValue("id"))
	if d == nil {
		return
	}
	if file, maxAge, kind, _ := s.library.Cover(d); file != "" {
		serveFile(w, r, file, maxAge, kind)
		return
	}
	htmlError(w, 404) // the placeholder is an SVG, which the TVs do not show
}

var segmentName = regexp.MustCompile(`^seg(\d{5})\.ts$`)

// segments are the segments a plain video's playlist lists, by number, in order.
func segments(playlist []byte) []int {
	var out []int
	for _, l := range strings.Split(string(playlist), "\n") {
		if m := segmentName.FindStringSubmatch(strings.TrimSpace(l)); m != nil {
			n, _ := strconv.Atoi(m[1])
			out = append(out, n)
		}
	}
	return out
}

// handleDLNAPlay is a disc's live stream: GET /dlna/play/<id>.ts. The disc opens in a session of the player
// (see DLNAPlayer.Open), its plain video starts, and its segments go out one after the other as one MPEG-TS for
// as long as the renderer reads. A renderer seeks by asking again with TimeSeekRange.dlna.org; one that stops
// reading (paused) pauses the disc, which plays again once it reads again.
func (s *Server) handleDLNAPlay(w http.ResponseWriter, r *http.Request) {
	id, ok := strings.CutSuffix(r.PathValue("file"), ".ts")
	if !ok {
		htmlError(w, 404)
		return
	}
	d, u := s.dlnaDisc(w, id)
	if d == nil {
		return
	}
	seek, seeking := dlna.TimeSeek(r.Header.Get("TimeSeekRange.dlna.org"))
	h := w.Header()
	h.Set("Content-Type", dlna.MIME)
	// as DLNA spells them: some TVs read these two in their own case only
	h["transferMode.dlna.org"] = []string{"Streaming"}
	h["contentFeatures.dlna.org"] = []string{dlna.Features}
	h.Set("Cache-Control", "no-cache")
	if r.Method == http.MethodHead { // what a renderer asks before it plays: nothing opens yet
		w.WriteHeader(200)
		return
	}
	sid, p, err := s.dlnaPlayer.Open(d, u)
	if err != nil {
		log.Printf("DLNA: opening %s: %v", d.ID, err)
		answerError(w, err)
		return
	}
	done := s.dlnaPlayer.Streaming(sid, u, d)
	defer done()
	if seeking {
		if err := p.Command(map[string]any{"action": "seek", "value": int64(seek)}); err != nil {
			log.Printf("DLNA: seeking %s to %.0f s: %v", d.ID, seek, err)
		} else {
			h["TimeSeekRange.dlna.org"] = []string{"npt=" + dlna.Duration(seek) + "-"}
		}
	}
	if err := p.StartPlainVideo(); err != nil {
		log.Printf("DLNA: the plain video of %s: %v", d.ID, err)
		answerError(w, err)
		return
	}
	w.WriteHeader(200)
	s.streamSegments(w, r, p, d)
}

// streamSegments writes the plain video's segments as they come, from the newest but one, until the renderer
// goes or the disc stops. A renderer that stops reading for a while (paused) pauses the disc.
func (s *Server) streamSegments(w http.ResponseWriter, r *http.Request, p *app.Playback, d *domain.Disc) {
	flusher, _ := w.(http.Flusher)
	next, idle := -1, time.Now()
	ctx := r.Context()
	for ctx.Err() == nil {
		if cur := p.Playing(); cur == nil || cur.ID != d.ID {
			return // stopped, or another disc
		}
		var list []int
		if f := p.PlainVideoFile("index.m3u8"); f != "" {
			if data, err := os.ReadFile(f); err == nil {
				list = segments(data)
			}
		}
		if next < 0 && len(list) > 0 {
			next = list[max(len(list)-2, 0)]
		}
		if len(list) > 0 && next < list[0] {
			next = list[0] // behind the window (a renderer that read slowly): the oldest still there
		}
		wrote := false
		for _, n := range list {
			if n < next {
				continue
			}
			f := p.PlainVideoFile("seg" + strconv.Itoa(100000 + n)[1:] + ".ts")
			if f == "" {
				break
			}
			if !s.writeSegment(w, f, p) {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
			next, wrote = n+1, true
		}
		if wrote {
			idle = time.Now()
		} else if time.Since(idle) > 20*time.Second {
			log.Printf("DLNA: the plain video of %s stopped coming", d.ID)
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// writeSegment copies a segment to the renderer; false when it is gone. A write that waits more than a few
// seconds is a renderer that paused: the disc pauses until it reads again.
func (s *Server) writeSegment(w http.ResponseWriter, file string, p *app.Playback) bool {
	f, err := os.Open(file)
	if err != nil {
		return true // gone already: the next one
	}
	defer f.Close()
	finished := make(chan struct{})
	paused := make(chan bool, 1)
	go func() {
		select {
		case <-finished:
			paused <- false
		case <-time.After(3 * time.Second):
			_ = p.Command(map[string]any{"action": "pause"})
			<-finished
			paused <- true
		}
	}()
	_, err = io.Copy(w, f)
	close(finished)
	if <-paused && err == nil {
		_ = p.Command(map[string]any{"action": "play"}) // reading again (gone: it stays paused, and closes in a while)
	}
	return err == nil
}
