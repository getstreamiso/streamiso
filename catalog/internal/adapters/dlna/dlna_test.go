package dlna

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type tree struct{}

func (tree) Object(id string) (Object, bool) {
	switch id {
	case "0":
		return Object{ID: "0", Parent: "-1", Title: "Root", Container: true, Count: 2}, true
	case "a":
		return Object{ID: "a", Parent: "0", Title: "Heat & Co", Class: "object.item.videoItem.movie", Play: "/dlna/play/a.ts",
			Cover: "/dlna/cover/a", Duration: 3723.5, Year: 1995}, true
	}
	return Object{}, false
}

func (t tree) Children(id string) []Object {
	if id != "0" {
		return nil
	}
	a, _ := t.Object("a")
	return []Object{{ID: "f", Parent: "0", Title: "Folder", Container: true, Count: 0}, a}
}

func newServer(on bool) http.Handler {
	s := &Server{Tree: func() Tree {
		if on {
			return tree{}
		}
		return nil
	}, Device: func() Device { return Device{UUID: "1234", Name: "My <server>", Version: "1.0"} },
		UpdateID: func() uint32 { return 7 }}
	mux := http.NewServeMux()
	s.Handle(mux)
	return mux
}

func soap(h http.Handler, service, action, args string) (int, string) {
	body := `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:` + action +
		` xmlns:u="urn:schemas-upnp-org:service:ContentDirectory:1">` + args + `</u:` + action + `></s:Body></s:Envelope>`
	r := httptest.NewRequest("POST", "/dlna/control/"+service, strings.NewReader(body))
	r.Host = "192.168.0.10:8080"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

func TestOff(t *testing.T) {
	w := httptest.NewRecorder()
	newServer(false).ServeHTTP(w, httptest.NewRequest("GET", "/dlna/device.xml", nil))
	if w.Code != 404 {
		t.Errorf("off: %d", w.Code)
	}
}

func TestDescription(t *testing.T) {
	h := newServer(true)
	for path, want := range map[string]string{"/dlna/device.xml": "<friendlyName>My &lt;server&gt;</friendlyName>",
		"/dlna/cds.xml": "<name>Browse</name>", "/dlna/cms.xml": "<name>GetProtocolInfo</name>"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: %d %s", path, w.Code, w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/dlna/device.xml", nil))
	if !strings.Contains(w.Body.String(), "<UDN>uuid:1234</UDN>") {
		t.Errorf("udn: %s", w.Body.String())
	}
	r := httptest.NewRequest("SUBSCRIBE", "/dlna/event/cds", nil)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 || w.Header().Get("SID") == "" {
		t.Errorf("subscribe: %d %v", w.Code, w.Header())
	}
}

func TestBrowse(t *testing.T) {
	h := newServer(true)
	code, body := soap(h, "cds", "Browse", "<ObjectID>0</ObjectID><BrowseFlag>BrowseDirectChildren</BrowseFlag><StartingIndex>0</StartingIndex><RequestedCount>0</RequestedCount>")
	for _, want := range []string{"<NumberReturned>2</NumberReturned>", "<TotalMatches>2</TotalMatches>", "<UpdateID>7</UpdateID>",
		"&lt;container id=&#34;f&#34;", "Heat &amp;amp; Co", "http://192.168.0.10:8080/dlna/play/a.ts",
		`duration=&#34;1:02:03.500&#34;`, "http://192.168.0.10:8080/dlna/cover/a", "1995-01-01", "BrowseResponse"} {
		if code != 200 || !strings.Contains(body, want) {
			t.Errorf("children: missing %s in %d %s", want, code, body)
		}
	}
	// a page of one, from the second
	if code, body := soap(h, "cds", "Browse", "<ObjectID>0</ObjectID><BrowseFlag>BrowseDirectChildren</BrowseFlag><StartingIndex>1</StartingIndex><RequestedCount>1</RequestedCount>"); code != 200 ||
		!strings.Contains(body, "<NumberReturned>1</NumberReturned>") || !strings.Contains(body, "<TotalMatches>2</TotalMatches>") || strings.Contains(body, "Folder") {
		t.Errorf("a page: %d %s", code, body)
	}
	if code, body := soap(h, "cds", "Browse", "<ObjectID>a</ObjectID><BrowseFlag>BrowseMetadata</BrowseFlag>"); code != 200 ||
		!strings.Contains(body, "<NumberReturned>1</NumberReturned>") || !strings.Contains(body, "a.ts") {
		t.Errorf("metadata: %d %s", code, body)
	}
	if code, body := soap(h, "cds", "Browse", "<ObjectID>nope</ObjectID><BrowseFlag>BrowseMetadata</BrowseFlag>"); code != 500 || !strings.Contains(body, "<errorCode>701</errorCode>") {
		t.Errorf("unknown: %d %s", code, body)
	}
	if code, body := soap(h, "cds", "Browse", "<ObjectID>a</ObjectID><BrowseFlag>BrowseDirectChildren</BrowseFlag>"); code != 500 || !strings.Contains(body, "<errorCode>720</errorCode>") {
		t.Errorf("children of a disc: %d %s", code, body)
	}
	if code, body := soap(h, "cds", "Nope", ""); code != 500 || !strings.Contains(body, "<errorCode>401</errorCode>") {
		t.Errorf("unknown action: %d %s", code, body)
	}
	if code, body := soap(h, "cms", "GetProtocolInfo", ""); code != 200 || !strings.Contains(body, "http-get:*:video/mp2t:DLNA.ORG_OP=10") {
		t.Errorf("protocol info: %d %s", code, body)
	}
	if code, body := soap(h, "cds", "GetSystemUpdateID", ""); code != 200 || !strings.Contains(body, "<Id>7</Id>") {
		t.Errorf("update id: %d %s", code, body)
	}
}

func TestTimeSeek(t *testing.T) {
	for h, want := range map[string]float64{"npt=125.5-": 125.5, "npt=1:02:03-": 3723, "npt=0:10.5-0:20": 10.5, " npt=0-": 0} {
		if got, ok := TimeSeek(h); !ok || got != want {
			t.Errorf("%q: %v %v", h, got, ok)
		}
	}
	for _, h := range []string{"", "bytes=0-", "npt=-", "npt=1:70:00-", "npt=x-", "npt=1:2:3:4-"} {
		if _, ok := TimeSeek(h); ok {
			t.Errorf("%q: taken", h)
		}
	}
}

func TestSearch(t *testing.T) {
	msg := "M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 2\r\nST: ssdp:all\r\n\r\n"
	st, mx, ok := ParseSearch([]byte(msg))
	if !ok || st != "ssdp:all" || mx != 2 {
		t.Fatalf("parsed: %q %d %v", st, mx, ok)
	}
	if _, _, ok := ParseSearch([]byte("NOTIFY * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nNTS: ssdp:alive\r\n\r\n")); ok {
		t.Error("a notify is no search")
	}
	s := &SSDP{Device: func() Device { return Device{UUID: "1234", Version: "1.0"} }, On: func() bool { return true }, Port: 8080}
	local := net.IPv4(192, 168, 0, 10)
	if got := s.Answers("ssdp:all", local); len(got) != 5 {
		t.Errorf("all: %d answers", len(got))
	}
	got := s.Answers("urn:schemas-upnp-org:device:MediaServer:1", local)
	if len(got) != 1 || !strings.Contains(string(got[0]), "LOCATION: http://192.168.0.10:8080/dlna/device.xml\r\n") ||
		!strings.Contains(string(got[0]), "USN: uuid:1234::urn:schemas-upnp-org:device:MediaServer:1\r\n") {
		t.Errorf("media server: %q", got)
	}
	if got := s.Answers("uuid:1234", local); len(got) != 1 || !strings.Contains(string(got[0]), "USN: uuid:1234\r\n") {
		t.Errorf("uuid: %q", got)
	}
	if got := s.Answers("urn:schemas-upnp-org:device:MediaRenderer:1", local); len(got) != 0 {
		t.Errorf("a renderer: %q", got)
	}
	if n := string(s.Notify(rootDevice, "ssdp:alive", local)); !strings.HasPrefix(n, "NOTIFY * HTTP/1.1\r\n") ||
		!strings.Contains(n, "NTS: ssdp:alive\r\n") || !strings.Contains(n, "LOCATION: ") {
		t.Errorf("alive: %q", n)
	}
	if n := string(s.Notify(rootDevice, "ssdp:byebye", local)); strings.Contains(n, "LOCATION") {
		t.Errorf("bye: %q", n)
	}
}

func TestParseDevice(t *testing.T) {
	d, err := ParseDevice([]byte(fmtDevice("My &amp; server", "1.2", "abcd-1")))
	if err != nil || d != (Device{UUID: "abcd-1", Name: "My & server", Version: "1.2"}) {
		t.Errorf("%+v %v", d, err)
	}
	if _, err := ParseDevice([]byte("<root/>")); err == nil {
		t.Error("no UDN")
	}
}

func fmtDevice(name, version, uuid string) string {
	return strings.NewReplacer("%s", "").Replace(deviceXML[:strings.Index(deviceXML, "<friendlyName>")]) +
		"<friendlyName>" + name + "</friendlyName><modelNumber>" + version + "</modelNumber><UDN>uuid:" + uuid + "</UDN></device></root>"
}

// A search sent to the server's socket gets its answer back.
func TestServe(t *testing.T) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Skip(err)
	}
	s := &SSDP{Device: func() Device { return Device{UUID: "1234"} }, On: func() bool { return true }, Port: 8080,
		Local: func(net.IP) net.IP { return net.IPv4(127, 0, 0, 1) }}
	go func() { _ = s.Serve(conn, time.Hour) }()
	defer conn.Close()
	client, err := net.DialUDP("udp4", nil, conn.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	_, _ = client.Write([]byte("M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 1\r\nST: upnp:rootdevice\r\n\r\n"))
	_ = client.SetReadDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, 2048)
	n, err := client.Read(buf)
	if err != nil || !strings.Contains(string(buf[:n]), "ST: upnp:rootdevice") {
		t.Errorf("answer: %v %q", err, buf[:n])
	}
}
