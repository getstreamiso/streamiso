package discovery

import (
	"encoding/json"
	"net"
	"testing"
	"time"
)

func TestServe(t *testing.T) {
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- Serve(conn, func() Answer {
			return Answer{Product: "StreamISO", Version: "1.0", ID: "abc", Name: "Sala", Port: 8080, Hosts: []string{}}
		})
	}()

	app, err := net.DialUDP("udp", nil, conn.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	read := func() (*Answer, error) {
		buf := make([]byte, 512)
		_ = app.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
		n, err := app.Read(buf)
		if err != nil {
			return nil, err
		}
		var a Answer
		return &a, json.Unmarshal(buf[:n], &a)
	}

	// Something else gets no answer.
	if _, err := app.Write([]byte("who is JellyfinServer?")); err != nil {
		t.Fatal(err)
	}
	if a, err := read(); err == nil {
		t.Fatalf("answered another question: %+v", a)
	}

	if _, err := app.Write([]byte(" Who is StreamISO?\n")); err != nil {
		t.Fatal(err)
	}
	a, err := read()
	if err != nil {
		t.Fatal(err)
	}
	if a.Product != "StreamISO" || a.ID != "abc" || a.Name != "Sala" || a.Port != 8080 {
		t.Errorf("answer: %+v", a)
	}

	conn.Close()
	if err := <-done; err != nil {
		t.Errorf("closing: %v", err)
	}
}

func TestNearby(t *testing.T) {
	for ip, want := range map[string]bool{
		"192.168.0.12": true, "10.1.2.3": true, "172.17.0.1": true, "127.0.0.1": true, "169.254.10.1": true,
		"100.101.102.103": true, "fd7a:115c:a1e0::1": true, "::1": true, "fe80::1": true, "::ffff:192.168.0.5": true,
		"8.8.8.8": false, "100.128.0.1": false, "2001:4860::8888": false,
	} {
		if got := nearby(&net.UDPAddr{IP: net.ParseIP(ip), Port: 5000}); got != want {
			t.Errorf("%s: %v", ip, got)
		}
	}
	if nearby(&net.TCPAddr{IP: net.ParseIP("192.168.0.1")}) {
		t.Error("a TCP address")
	}
}
