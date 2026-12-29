package dlna

// SSDP, the way UPnP devices find each other: a client sends an M-SEARCH to the multicast group, by UDP, and
// every device that has what it searches for answers it, by unicast, with the address of its description
// (LOCATION). The devices also send NOTIFY ssdp:alive to the group now and then, and ssdp:byebye when they go.
//
// It only answers addresses of a home network (see discovery.Home), as the discovery of the apps does.

import (
	"bufio"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"streamiso/internal/adapters/discovery"
)

// Group is SSDP's multicast address.
var Group = &net.UDPAddr{IP: net.IPv4(239, 255, 255, 250), Port: 1900}

// The kinds of search the server answers, and what it says it is in its NOTIFYs.
const (
	rootDevice  = "upnp:rootdevice"
	mediaServer = "urn:schemas-upnp-org:device:MediaServer:1"
)

func targets(uuid string) []string {
	return []string{rootDevice, "uuid:" + uuid, mediaServer, cdsType, cmsType}
}

// usn is the unique name of a target: uuid:<id>::<target>, or the uuid alone for the uuid's own.
func usn(uuid, target string) string {
	if target == "uuid:"+uuid {
		return target
	}
	return "uuid:" + uuid + "::" + target
}

// SSDP answers searches and says the server is there.
type SSDP struct {
	Device func() Device
	On     func() bool // DLNA is on: the settings name the account it browses as
	Port   int         // the HTTP port the description is at
	// Local is the address of this machine that a client at an address reaches it by (nil: the one the
	// routing table picks, see localFor).
	Local func(to net.IP) net.IP
}

// Serve answers the searches that arrive on conn (joined to Group) until it is closed, and sends a NOTIFY
// ssdp:alive every interval while DLNA is on.
func (s *SSDP) Serve(conn *net.UDPConn, interval time.Duration) error {
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		was := false
		for {
			on := s.On()
			if on {
				s.notify(conn, "ssdp:alive")
			} else if was {
				s.Bye(conn) // turned off
			}
			was = on
			select {
			case <-stop:
				return
			case <-t.C:
			}
		}
	}()
	buf := make([]byte, 2048)
	answering := make(chan struct{}, 32) // the answers waiting to go: a flood of searches does not pile them up
	failures := 0
	for {
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			if failures++; failures > 10 {
				return err
			}
			log.Printf("DLNA: reading a search: %v", err)
			time.Sleep(time.Duration(failures) * 100 * time.Millisecond)
			continue
		}
		failures = 0
		if !s.On() || !home(from.IP) {
			continue
		}
		st, mx, ok := ParseSearch(buf[:n])
		if !ok {
			continue
		}
		for _, answer := range s.Answers(st, s.local(from.IP)) {
			select {
			case answering <- struct{}{}:
			default:
				continue
			}
			go func(a []byte) {
				defer func() { <-answering }()
				time.Sleep(time.Duration(min(mx, 1)) * 100 * time.Millisecond)
				if _, err := conn.WriteToUDP(a, from); err != nil {
					log.Printf("DLNA: answering %s: %v", from, err)
				}
			}(answer)
		}
	}
}

func home(ip net.IP) bool {
	a, ok := netip.AddrFromSlice(ip)
	return ok && discovery.Home(a)
}

func (s *SSDP) local(to net.IP) net.IP {
	if s.Local != nil {
		return s.Local(to)
	}
	return localFor(to)
}

// localFor is the address the routing table sends to an address from.
func localFor(to net.IP) net.IP {
	c, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: to, Port: 1900})
	if err != nil {
		return nil
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).IP
}

// ParseSearch reads an M-SEARCH: what it searches for (ST) and how many seconds the answers may be spread over
// (MX). ok is false for anything else (the NOTIFYs of the other devices).
func ParseSearch(data []byte) (st string, mx int, ok bool) {
	req, err := http.ReadRequest(bufio.NewReader(bytes.NewReader(data)))
	if err != nil || req.Method != "M-SEARCH" || strings.Trim(req.Header.Get("MAN"), `"`) != "ssdp:discover" {
		return "", 0, false
	}
	_, _ = fmt.Sscan(req.Header.Get("MX"), &mx)
	return strings.TrimSpace(req.Header.Get("ST")), mx, true
}

// Answers are the answers to a search for st, with the description at the address local: one for each
// target that matches (ssdp:all: every one), none when nothing does.
func (s *SSDP) Answers(st string, local net.IP) [][]byte {
	if local == nil {
		return nil
	}
	d := s.Device()
	var out [][]byte
	for _, t := range targets(d.UUID) {
		if st != "ssdp:all" && !strings.EqualFold(st, t) {
			continue
		}
		out = append(out, []byte("HTTP/1.1 200 OK\r\n"+
			"CACHE-CONTROL: max-age=1800\r\n"+
			"DATE: "+time.Now().UTC().Format(http.TimeFormat)+"\r\n"+
			"EXT:\r\n"+
			"LOCATION: "+s.location(local)+"\r\n"+
			"SERVER: "+server(d)+"\r\n"+
			"ST: "+t+"\r\n"+
			"USN: "+usn(d.UUID, t)+"\r\n"+
			"Content-Length: 0\r\n\r\n"))
	}
	return out
}

func (s *SSDP) location(local net.IP) string {
	return fmt.Sprintf("http://%s/dlna/device.xml", net.JoinHostPort(local.String(), fmt.Sprint(s.Port)))
}

func server(d Device) string { return "Linux/1 UPnP/1.0 StreamISO/" + d.Version }

// Notify is the NOTIFY of a target: nts is ssdp:alive or ssdp:byebye.
func (s *SSDP) Notify(target, nts string, local net.IP) []byte {
	d := s.Device()
	msg := "NOTIFY * HTTP/1.1\r\n" +
		"HOST: 239.255.255.250:1900\r\n" +
		"NT: " + target + "\r\n" +
		"NTS: " + nts + "\r\n" +
		"USN: " + usn(d.UUID, target) + "\r\n"
	if nts == "ssdp:alive" {
		msg += "CACHE-CONTROL: max-age=1800\r\n" +
			"LOCATION: " + s.location(local) + "\r\n" +
			"SERVER: " + server(d) + "\r\n"
	}
	return []byte(msg + "\r\n")
}

func (s *SSDP) notify(conn *net.UDPConn, nts string) {
	local := s.local(Group.IP)
	if local == nil {
		return
	}
	for _, t := range targets(s.Device().UUID) {
		_, _ = conn.WriteToUDP(s.Notify(t, nts, local), Group)
	}
}

// Bye says the server goes (when DLNA is turned off).
func (s *SSDP) Bye(conn *net.UDPConn) { s.notify(conn, "ssdp:byebye") }

// ParseDevice reads a device description (deviceXML): who the server says it is.
func ParseDevice(data []byte) (Device, error) {
	var root struct {
		Device struct {
			Name    string `xml:"friendlyName"`
			Version string `xml:"modelNumber"`
			UDN     string `xml:"UDN"`
		} `xml:"device"`
	}
	if err := xml.Unmarshal(data, &root); err != nil {
		return Device{}, err
	}
	uuid, ok := strings.CutPrefix(strings.TrimSpace(root.Device.UDN), "uuid:")
	if !ok || uuid == "" {
		return Device{}, errors.New("no UDN")
	}
	return Device{UUID: uuid, Name: root.Device.Name, Version: root.Device.Version}, nil
}
