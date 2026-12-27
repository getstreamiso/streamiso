// Package dlna makes the catalog a UPnP media server (DLNA's DMS), so a TV's or a phone's own player can find
// it on the network, browse its discs and play one. It is only the server's side of UPnP:
//
//   - SSDP (ssdp.go): answers the searches sent to 239.255.255.250:1900, and says now and then that it is there;
//   - the description of the device and of its two services (ContentDirectory, ConnectionManager);
//   - their SOAP control: Browse for the folders and the discs, and what a renderer asks before it plays.
//
// What the folders hold, and the address each disc plays at, is the Tree's: the catalog makes it for the account
// the settings name (app/dlna.go), and plays a disc as a live MPEG-TS (httpapi/dlna.go).
package dlna

import (
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Object is a folder (Container) or a disc that plays.
type Object struct {
	ID, Parent, Title string
	Container         bool
	Count             int // a folder's objects
	// a disc's
	Class    string  // object.item.videoItem.movie, …
	Play     string  // the address it plays at, from the server's root: /dlna/play/<id>
	Cover    string  // its cover's, or ""
	Duration float64 // seconds, 0 when not known
	Year     int     // 0 when not known
	Synopsis string
}

// Tree is what the server offers: "0" is the root folder.
type Tree interface {
	Object(id string) (Object, bool)
	Children(id string) []Object
}

// Device is who the server says it is.
type Device struct {
	UUID    string // the same at every start (the server's id)
	Name    string // the name the TVs list it by
	Version string
}

// MIME is what a disc plays as: an MPEG transport stream, H.264 and AAC.
const MIME = "video/mp2t"

// Features is what a renderer may do with a disc's stream (contentFeatures.dlna.org): seek by time (OP=10, not
// by bytes: the stream is made as it plays), a live stream (the flags' streaming mode, DLNA 1.5).
const Features = "DLNA.ORG_OP=10;DLNA.ORG_CI=0;DLNA.ORG_FLAGS=01500000000000000000000000000000"

// Server answers UPnP's HTTP side under /dlna/. tree is nil while DLNA is off; then everything is a 404.
type Server struct {
	Tree   func() Tree
	Device func() Device
	// SystemUpdateID changes when the library does, so a client lists it again; 0 if never.
	UpdateID func() uint32
}

// Handle adds the server's addresses to a mux.
func (s *Server) Handle(mux *http.ServeMux) {
	mux.HandleFunc("GET /dlna/device.xml", s.on(s.description))
	mux.HandleFunc("GET /dlna/cds.xml", s.on(text(contentDirectorySCPD)))
	mux.HandleFunc("GET /dlna/cms.xml", s.on(text(connectionManagerSCPD)))
	mux.HandleFunc("POST /dlna/control/{service}", s.on(s.control))
	// Events: a renderer may subscribe before it browses; it is let to, and nothing is ever sent (the library's
	// changes are in SystemUpdateID, which it asks again when it lists a folder).
	mux.HandleFunc("/dlna/event/{service}", s.on(subscribe))
}

// on answers 404 while DLNA is off.
func (s *Server) on(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.Tree() == nil {
			http.NotFound(w, r)
			return
		}
		h(w, r)
	}
}

func text(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", `text/xml; charset="utf-8"`)
		_, _ = io.WriteString(w, body)
	}
}

func esc(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func (s *Server) description(w http.ResponseWriter, r *http.Request) {
	d := s.Device()
	text(fmt.Sprintf(deviceXML, esc(d.Name), esc(d.Version), esc(d.UUID)))(w, r)
}

func subscribe(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case "SUBSCRIBE":
		sid := r.Header.Get("SID")
		if sid == "" {
			sid = fmt.Sprintf("uuid:%x", time.Now().UnixNano())
		}
		w.Header().Set("SID", sid)
		w.Header().Set("TIMEOUT", "Second-1800")
	case "UNSUBSCRIBE":
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// ------------------------------------------------------------------------------------------------ SOAP

type envelope struct {
	Body struct {
		Action struct {
			XMLName xml.Name
			Args    []struct {
				XMLName xml.Name
				Value   string `xml:",chardata"`
			} `xml:",any"`
		} `xml:",any"`
	} `xml:"Body"`
}

// soapFault is a UPnP error: 401 Invalid Action, 402 Invalid Args, 701 No such object, 720 Cannot process.
func soapFault(w http.ResponseWriter, code int, desc string) {
	w.Header().Set("Content-Type", `text/xml; charset="utf-8"`)
	w.WriteHeader(http.StatusInternalServerError)
	fmt.Fprintf(w, `<?xml version="1.0" encoding="utf-8"?>
<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><s:Fault><faultcode>s:Client</faultcode><faultstring>UPnPError</faultstring><detail><UPnPError xmlns="urn:schemas-upnp-org:control-1-0"><errorCode>%d</errorCode><errorDescription>%s</errorDescription></UPnPError></detail></s:Fault></s:Body></s:Envelope>`, code, esc(desc))
}

func soapAnswer(w http.ResponseWriter, service, action string, out [][2]string) {
	var b strings.Builder
	for _, kv := range out {
		fmt.Fprintf(&b, "<%s>%s</%s>", kv[0], esc(kv[1]), kv[0])
	}
	w.Header().Set("Content-Type", `text/xml; charset="utf-8"`)
	w.Header().Set("EXT", "")
	fmt.Fprintf(w, `<?xml version="1.0" encoding="utf-8"?>
<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><u:%sResponse xmlns:u="%s">%s</u:%sResponse></s:Body></s:Envelope>`,
		action, service, b.String(), action)
}

const (
	cdsType = "urn:schemas-upnp-org:service:ContentDirectory:1"
	cmsType = "urn:schemas-upnp-org:service:ConnectionManager:1"
)

func (s *Server) control(w http.ResponseWriter, r *http.Request) {
	var env envelope
	if err := xml.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&env); err != nil {
		soapFault(w, 401, "Invalid Action")
		return
	}
	action := env.Body.Action.XMLName.Local
	args := map[string]string{}
	for _, a := range env.Body.Action.Args {
		args[a.XMLName.Local] = strings.TrimSpace(a.Value)
	}
	switch r.PathValue("service") + "/" + action {
	case "cds/Browse":
		s.browse(w, r, args)
	case "cds/GetSearchCapabilities":
		soapAnswer(w, cdsType, action, [][2]string{{"SearchCaps", ""}})
	case "cds/GetSortCapabilities":
		soapAnswer(w, cdsType, action, [][2]string{{"SortCaps", ""}})
	case "cds/GetSystemUpdateID":
		soapAnswer(w, cdsType, action, [][2]string{{"Id", strconv.FormatUint(uint64(s.updateID()), 10)}})
	case "cms/GetProtocolInfo":
		soapAnswer(w, cmsType, action, [][2]string{{"Source", "http-get:*:" + MIME + ":" + Features}, {"Sink", ""}})
	case "cms/GetCurrentConnectionIDs":
		soapAnswer(w, cmsType, action, [][2]string{{"ConnectionIDs", "0"}})
	case "cms/GetCurrentConnectionInfo":
		soapAnswer(w, cmsType, action, [][2]string{{"RcsID", "-1"}, {"AVTransportID", "-1"},
			{"ProtocolInfo", "http-get:*:" + MIME + ":" + Features}, {"PeerConnectionManager", ""},
			{"PeerConnectionID", "-1"}, {"Direction", "Output"}, {"Status", "OK"}})
	default:
		soapFault(w, 401, "Invalid Action")
	}
}

func (s *Server) updateID() uint32 {
	if s.UpdateID == nil {
		return 0
	}
	return s.UpdateID()
}

func (s *Server) browse(w http.ResponseWriter, r *http.Request, args map[string]string) {
	tree := s.Tree()
	id := args["ObjectID"]
	start, err1 := strconv.Atoi(orZero(args["StartingIndex"]))
	count, err2 := strconv.Atoi(orZero(args["RequestedCount"]))
	if err1 != nil || err2 != nil || start < 0 || count < 0 {
		soapFault(w, 402, "Invalid Args")
		return
	}
	obj, ok := tree.Object(id)
	if !ok {
		soapFault(w, 701, "No such object")
		return
	}
	base := "http://" + r.Host
	var list []Object
	total := 1
	switch args["BrowseFlag"] {
	case "BrowseMetadata":
		list = []Object{obj}
	case "BrowseDirectChildren":
		if !obj.Container {
			soapFault(w, 720, "Cannot process the request")
			return
		}
		all := tree.Children(id)
		total = len(all)
		start = min(start, total)
		end := total
		if count > 0 {
			end = min(start+count, total)
		}
		list = all[start:end]
	default:
		soapFault(w, 402, "Invalid Args")
		return
	}
	soapAnswer(w, cdsType, "Browse", [][2]string{{"Result", DIDL(list, base)},
		{"NumberReturned", strconv.Itoa(len(list))}, {"TotalMatches", strconv.Itoa(total)},
		{"UpdateID", strconv.FormatUint(uint64(s.updateID()), 10)}})
}

func orZero(s string) string {
	if s == "" {
		return "0"
	}
	return s
}

// DIDL is the objects in DIDL-Lite, with their addresses under base (http://host:port).
func DIDL(list []Object, base string) string {
	var b strings.Builder
	b.WriteString(`<DIDL-Lite xmlns="urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:upnp="urn:schemas-upnp-org:metadata-1-0/upnp/" xmlns:dlna="urn:schemas-dlna-org:metadata-1-0/">`)
	for _, o := range list {
		if o.Container {
			fmt.Fprintf(&b, `<container id="%s" parentID="%s" restricted="1" searchable="0" childCount="%d"><dc:title>%s</dc:title><upnp:class>object.container.storageFolder</upnp:class></container>`,
				attr(o.ID), attr(o.Parent), o.Count, esc(o.Title))
			continue
		}
		fmt.Fprintf(&b, `<item id="%s" parentID="%s" restricted="1"><dc:title>%s</dc:title><upnp:class>%s</upnp:class>`,
			attr(o.ID), attr(o.Parent), esc(o.Title), esc(o.Class))
		if o.Year > 0 {
			fmt.Fprintf(&b, "<dc:date>%04d-01-01</dc:date>", o.Year)
		}
		if o.Synopsis != "" {
			fmt.Fprintf(&b, "<dc:description>%s</dc:description>", esc(o.Synopsis))
		}
		if o.Cover != "" {
			fmt.Fprintf(&b, `<upnp:albumArtURI dlna:profileID="JPEG_TN">%s</upnp:albumArtURI>`, esc(base+o.Cover))
		}
		b.WriteString(`<res protocolInfo="http-get:*:` + MIME + ":" + Features + `"`)
		if o.Duration > 0 {
			b.WriteString(` duration="` + Duration(o.Duration) + `"`)
		}
		fmt.Fprintf(&b, ">%s</res></item>", esc(base+o.Play))
	}
	b.WriteString("</DIDL-Lite>")
	return b.String()
}

func attr(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return strings.ReplaceAll(b.String(), `"`, "&#34;")
}

// Duration is seconds as DLNA writes them: H:MM:SS.mmm.
func Duration(sec float64) string {
	ms := int64(sec*1000 + 0.5)
	return fmt.Sprintf("%d:%02d:%02d.%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

// TimeSeek is where a renderer asks a stream to start (TimeSeekRange.dlna.org: npt=<start>-[<end>]), in
// seconds: npt is seconds ("125.5") or H:MM:SS(.mmm). ok is false without one.
func TimeSeek(h string) (sec float64, ok bool) {
	h = strings.TrimSpace(h)
	if !strings.HasPrefix(h, "npt=") {
		return 0, false
	}
	start, _, _ := strings.Cut(h[4:], "-")
	start = strings.TrimSpace(start)
	if start == "" {
		return 0, false
	}
	parts := strings.Split(start, ":")
	if len(parts) > 3 {
		return 0, false
	}
	for i, p := range parts {
		v, err := strconv.ParseFloat(p, 64)
		if err != nil || v < 0 || (i > 0 && v >= 60) {
			return 0, false
		}
		sec = sec*60 + v
	}
	return sec, true
}

// ------------------------------------------------------------------------------------------------ XML

const deviceXML = `<?xml version="1.0" encoding="utf-8"?>
<root xmlns="urn:schemas-upnp-org:device-1-0" xmlns:dlna="urn:schemas-dlna-org:device-1-0">
<specVersion><major>1</major><minor>0</minor></specVersion>
<device>
<deviceType>urn:schemas-upnp-org:device:MediaServer:1</deviceType>
<friendlyName>%s</friendlyName>
<manufacturer>StreamISO</manufacturer>
<manufacturerURL>https://github.com/getstreamiso/streamiso</manufacturerURL>
<modelName>StreamISO</modelName>
<modelNumber>%s</modelNumber>
<UDN>uuid:%s</UDN>
<dlna:X_DLNADOC>DMS-1.50</dlna:X_DLNADOC>
<serviceList>
<service><serviceType>urn:schemas-upnp-org:service:ContentDirectory:1</serviceType><serviceId>urn:upnp-org:serviceId:ContentDirectory</serviceId><SCPDURL>/dlna/cds.xml</SCPDURL><controlURL>/dlna/control/cds</controlURL><eventSubURL>/dlna/event/cds</eventSubURL></service>
<service><serviceType>urn:schemas-upnp-org:service:ConnectionManager:1</serviceType><serviceId>urn:upnp-org:serviceId:ConnectionManager</serviceId><SCPDURL>/dlna/cms.xml</SCPDURL><controlURL>/dlna/control/cms</controlURL><eventSubURL>/dlna/event/cms</eventSubURL></service>
</serviceList>
</device>
</root>`

func scpd(actions, vars string) string {
	return `<?xml version="1.0" encoding="utf-8"?>
<scpd xmlns="urn:schemas-upnp-org:service-1-0"><specVersion><major>1</major><minor>0</minor></specVersion><actionList>` +
		actions + `</actionList><serviceStateTable>` + vars + `</serviceStateTable></scpd>`
}

func action(name string, args ...string) string {
	var b strings.Builder
	b.WriteString("<action><name>" + name + "</name><argumentList>")
	for _, a := range args { // "in:Name:Variable" or "out:Name:Variable"
		p := strings.SplitN(a, ":", 3)
		b.WriteString("<argument><name>" + p[1] + "</name><direction>" + p[0] + "</direction><relatedStateVariable>" +
			p[2] + "</relatedStateVariable></argument>")
	}
	b.WriteString("</argumentList></action>")
	return b.String()
}

func stateVar(name, typ string, events bool, allowed ...string) string {
	ev := "no"
	if events {
		ev = "yes"
	}
	out := `<stateVariable sendEvents="` + ev + `"><name>` + name + "</name><dataType>" + typ + "</dataType>"
	if len(allowed) > 0 {
		out += "<allowedValueList>"
		for _, a := range allowed {
			out += "<allowedValue>" + a + "</allowedValue>"
		}
		out += "</allowedValueList>"
	}
	return out + "</stateVariable>"
}

var contentDirectorySCPD = scpd(
	action("Browse", "in:ObjectID:A_ARG_TYPE_ObjectID", "in:BrowseFlag:A_ARG_TYPE_BrowseFlag",
		"in:Filter:A_ARG_TYPE_Filter", "in:StartingIndex:A_ARG_TYPE_Index", "in:RequestedCount:A_ARG_TYPE_Count",
		"in:SortCriteria:A_ARG_TYPE_SortCriteria", "out:Result:A_ARG_TYPE_Result",
		"out:NumberReturned:A_ARG_TYPE_Count", "out:TotalMatches:A_ARG_TYPE_Count", "out:UpdateID:A_ARG_TYPE_UpdateID")+
		action("GetSearchCapabilities", "out:SearchCaps:SearchCapabilities")+
		action("GetSortCapabilities", "out:SortCaps:SortCapabilities")+
		action("GetSystemUpdateID", "out:Id:SystemUpdateID"),
	stateVar("A_ARG_TYPE_ObjectID", "string", false)+
		stateVar("A_ARG_TYPE_BrowseFlag", "string", false, "BrowseMetadata", "BrowseDirectChildren")+
		stateVar("A_ARG_TYPE_Filter", "string", false)+stateVar("A_ARG_TYPE_Index", "ui4", false)+
		stateVar("A_ARG_TYPE_Count", "ui4", false)+stateVar("A_ARG_TYPE_SortCriteria", "string", false)+
		stateVar("A_ARG_TYPE_Result", "string", false)+stateVar("A_ARG_TYPE_UpdateID", "ui4", false)+
		stateVar("SearchCapabilities", "string", false)+stateVar("SortCapabilities", "string", false)+
		stateVar("SystemUpdateID", "ui4", true))

var connectionManagerSCPD = scpd(
	action("GetProtocolInfo", "out:Source:SourceProtocolInfo", "out:Sink:SinkProtocolInfo")+
		action("GetCurrentConnectionIDs", "out:ConnectionIDs:CurrentConnectionIDs")+
		action("GetCurrentConnectionInfo", "in:ConnectionID:A_ARG_TYPE_ConnectionID",
			"out:RcsID:A_ARG_TYPE_RcsID", "out:AVTransportID:A_ARG_TYPE_AVTransportID",
			"out:ProtocolInfo:A_ARG_TYPE_ProtocolInfo", "out:PeerConnectionManager:A_ARG_TYPE_ConnectionManager",
			"out:PeerConnectionID:A_ARG_TYPE_ConnectionID", "out:Direction:A_ARG_TYPE_Direction",
			"out:Status:A_ARG_TYPE_ConnectionStatus"),
	stateVar("SourceProtocolInfo", "string", true)+stateVar("SinkProtocolInfo", "string", true)+
		stateVar("CurrentConnectionIDs", "string", true)+stateVar("A_ARG_TYPE_ConnectionID", "i4", false)+
		stateVar("A_ARG_TYPE_RcsID", "i4", false)+stateVar("A_ARG_TYPE_AVTransportID", "i4", false)+
		stateVar("A_ARG_TYPE_ProtocolInfo", "string", false)+stateVar("A_ARG_TYPE_ConnectionManager", "string", false)+
		stateVar("A_ARG_TYPE_Direction", "string", false, "Input", "Output")+
		stateVar("A_ARG_TYPE_ConnectionStatus", "string", false, "OK", "ContentFormatMismatch",
			"InsufficientBandwidth", "UnreliableChannel", "Unknown"))
