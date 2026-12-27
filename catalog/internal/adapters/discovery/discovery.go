// Package discovery answers apps that look for StreamISO on the local network: an app sends Question by UDP to
// the discovery port (7360 unless DISCOVERY_PORT says another; Jellyfin's is 7359), to the network's broadcast
// address or to one server, and every StreamISO server there answers with an Answer in JSON, back to the
// address and port it came from. The app takes the server's address from where the answer came from, and its
// port from the answer.
//
// It only answers addresses of a home network (private, loopback, link-local and Tailscale's), so a server
// reachable from the internet cannot be used to send answers to someone who did not ask.
package discovery

import (
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/netip"
	"strings"
)

// Question is what an app sends.
const Question = "who is StreamISO?"

// Answer is what the server answers.
type Answer struct {
	Product string   `json:"product"` // always "StreamISO"
	Version string   `json:"version"`
	ID      string   `json:"id"`    // the same at every address the server is reached by
	Name    string   `json:"name"`  // the server's name, from the settings
	Port    int      `json:"port"`  // the web page and the API's port
	Hosts   []string `json:"hosts"` // other names the server is reached by (the settings' server names)
}

// Serve answers on conn until it is closed. answer gives what to answer, read again each time.
func Serve(conn net.PacketConn, answer func() Answer) error {
	buf := make([]byte, 512)
	for {
		n, from, err := conn.ReadFrom(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		if !strings.EqualFold(strings.TrimSpace(string(buf[:n])), Question) || !nearby(from) {
			continue
		}
		body, err := json.Marshal(answer())
		if err != nil {
			continue
		}
		if _, err := conn.WriteTo(body, from); err != nil {
			log.Printf("Discovery: answering %s: %v", from, err)
		}
	}
}

// tailscale is the address range Tailscale gives its devices (carrier-grade NAT's).
var tailscale = netip.MustParsePrefix("100.64.0.0/10")

// nearby tells whether the address is one of a home network.
func nearby(addr net.Addr) bool {
	udp, ok := addr.(*net.UDPAddr)
	if !ok {
		return false
	}
	ip, ok := netip.AddrFromSlice(udp.IP)
	if !ok {
		return false
	}
	return Home(ip)
}

// Home tells whether an address is one of a home network: private, loopback, link-local or Tailscale's.
func Home(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || tailscale.Contains(ip)
}
