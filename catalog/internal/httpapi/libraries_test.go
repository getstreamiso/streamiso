package httpapi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"streamiso/internal/config"
)

// mediaRoot is a media root with a few folders: Movies (with a subfolder), Music, a hidden one, and a link
// that leads out of the root.
func mediaRoot(t *testing.T) string {
	t.Helper()
	root := filepath.ToSlash(t.TempDir())
	for _, d := range []string{"Movies/Kids", "Music", ".hidden"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	_ = os.Symlink(outside, filepath.Join(root, "Out")) // links may not be possible here: the test checks if it is there
	return root
}

func TestFolderBrowser(t *testing.T) {
	root := mediaRoot(t)
	srv := newAuthServer(t, config.Config{MediaRoot: root})
	srv.settings.LimitFolders(root)
	h := srv.Handler()
	_, _, admin := call(h, "POST", "/api/setup", `{"username":"Ana","name":"Ana","password":"secret-longer"}`, "")
	call(h, "POST", "/api/users", `{"username":"Bia","name":"Bia","password":"secret-longer"}`, admin)
	_, _, bia := call(h, "POST", "/api/auth/login", `{"username":"Bia","name":"Bia","password":"secret-longer"}`, "")

	if code, _, _ := call(h, "GET", "/api/folders", "", bia); code != 403 {
		t.Errorf("a user who is not an administrator browsed the folders: %d", code)
	}

	code, body, _ := call(h, "GET", "/api/folders", "", admin)
	var got struct {
		Root, Path, Parent string
		Folders            []struct{ Name, Path string }
	}
	if code != 200 || json.Unmarshal([]byte(body), &got) != nil {
		t.Fatalf("GET /api/folders: %d %s", code, body)
	}
	var names []string
	for _, f := range got.Folders {
		names = append(names, f.Name)
	}
	if got.Path != root || got.Parent != "" || strings.Join(names, ",") != "Movies,Music" {
		t.Errorf("the root: path=%q parent=%q folders=%v, want Movies and Music only (no file, hidden folder or link out)",
			got.Path, got.Parent, names)
	}

	code, body, _ = call(h, "GET", "/api/folders?path="+root+"/Movies", "", admin)
	if code != 200 || json.Unmarshal([]byte(body), &got) != nil || got.Parent != root || len(got.Folders) != 1 ||
		got.Folders[0].Path != root+"/Movies/Kids" {
		t.Errorf("a subfolder: %d %s", code, body)
	}

	for _, p := range []string{root + "/..", "/etc", root + "/Out", "relative"} {
		if code, body, _ := call(h, "GET", "/api/folders?path="+p, "", admin); code != 400 && code != 404 {
			t.Errorf("%s: %d %s, want it refused", p, code, body)
		}
	}
	if code, body, _ := call(h, "GET", "/api/folders?path="+root+"/Gone", "", admin); code != 404 ||
		!strings.Contains(body, `"folder_not_found"`) {
		t.Errorf("a missing folder: %d %s", code, body)
	}
}

func TestLibrariesSettings(t *testing.T) {
	root := mediaRoot(t)
	srv := newAuthServer(t, config.Config{MediaRoot: root})
	srv.settings.LimitFolders(root)
	h := srv.Handler()
	_, _, admin := call(h, "POST", "/api/setup", `{"username":"Ana","name":"Ana","password":"secret-longer"}`, "")

	if _, body, _ := call(h, "GET", "/api/settings", "", admin); !strings.Contains(body, `"libraries":[]`) ||
		!strings.Contains(body, `"library_kind":["video","music"]`) || !strings.Contains(body, `"library_icon":["movie",`) {
		t.Fatalf("no library at first: %s", body)
	}

	put := func(libraries string) (int, string) {
		code, body, _ := call(h, "PUT", "/api/settings", `{"libraries":`+libraries+`}`, admin)
		return code, body
	}
	code, body := put(`[{"name":"  Movies  ","kind":"Video","folders":["` + root + `/Movies/","` + root + `/Movies"],"icon":" Kids "},` +
		`{"name":"Music","kind":"music","folders":["` + root + `/Music"]}]`)
	var got struct {
		Settings struct {
			Libraries []struct {
				Name, Kind, Icon string
				Folders          []string
			}
		}
	}
	if code != 200 || json.Unmarshal([]byte(body), &got) != nil {
		t.Fatalf("PUT libraries: %d %s", code, body)
	}
	if l := got.Settings.Libraries; len(l) != 2 || l[0].Name != "Movies" || l[0].Kind != "video" || l[0].Icon != "kids" || l[1].Icon != "" ||
		len(l[0].Folders) != 1 || l[0].Folders[0] != root+"/Movies" {
		t.Errorf("after PUT: %+v", l)
	}

	for _, c := range []struct{ libraries, code string }{
		{`[{"name":"Elsewhere","kind":"video","folders":["/etc"]}]`, "folder_outside_media"},
		{`[{"name":"Up","kind":"video","folders":["` + root + `/../x"]}]`, "folder_outside_media"},
		{`[{"name":"Rel","kind":"video","folders":["Movies"]}]`, "bad_library_folder"},
		{`[{"name":"","kind":"video","folders":["` + root + `"]}]`, "library_name"},
		{`[{"name":"A","kind":"games","folders":["` + root + `"]}]`, "bad_library"},
		{`[{"name":"A","kind":"video","folders":[]}]`, "library_no_folder"},
		{`[{"name":"A","kind":"video","folders":["` + root + `"],"icon":"rocket"}]`, "bad_library"},
		{`[{"name":"A","kind":"video","folders":["` + root + `"]},{"name":"a","kind":"music","folders":["` + root + `"]}]`, "library_twice"},
	} {
		if code, body := put(c.libraries); code != 400 || !strings.Contains(body, `"`+c.code+`"`) {
			t.Errorf("%s: %d %s, want %s", c.libraries, code, body, c.code)
		}
	}
	if _, body, _ := call(h, "GET", "/api/settings", "", admin); !strings.Contains(body, root+"/Music") {
		t.Errorf("a refused change was kept: %s", body)
	}

	if code, body := put(`[]`); code != 200 || !strings.Contains(body, `"libraries":[]`) {
		t.Errorf("removing them all: %d %s", code, body)
	}
}
