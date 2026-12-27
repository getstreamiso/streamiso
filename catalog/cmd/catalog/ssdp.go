package main

// "catalog ssdp": SSDP alone, for a catalog that runs in a container. A container on Docker's own network does
// not get the home network's multicast, so the TVs' searches never reach the catalog's own SSDP. This runs on
// the host's network instead (the compose file's dlna service): it reads who the server is from the catalog's
// description, and answers with the address the TVs reach the catalog at (SERVER_IP and PUBLIC_PORT).

import (
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"streamiso/internal/adapters/dlna"
)

func runSSDP() {
	catalog := strings.TrimRight(os.Getenv("CATALOG_URL"), "/")
	if catalog == "" {
		catalog = "http://127.0.0.1:8080"
	}
	port, err := strconv.Atoi(os.Getenv("PUBLIC_PORT"))
	if err != nil || port <= 0 {
		port = 8080
	}
	var local net.IP
	for _, a := range strings.Split(os.Getenv("SERVER_IP"), ",") {
		if ip := net.ParseIP(strings.TrimSpace(a)); ip != nil && ip.To4() != nil {
			local = ip.To4()
			break
		}
	}
	var mu sync.Mutex
	var device dlna.Device
	var on bool
	var read time.Time
	client := &http.Client{Timeout: 5 * time.Second}
	// who the server is, asked again every 30 s: a 404 is DLNA off in its settings
	current := func() (dlna.Device, bool) {
		mu.Lock()
		defer mu.Unlock()
		if time.Since(read) < 30*time.Second {
			return device, on
		}
		read, on = time.Now(), false
		resp, err := client.Get(catalog + "/dlna/device.xml")
		if err != nil {
			log.Printf("DLNA: the catalog: %v", err)
			return device, on
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		if resp.StatusCode == 200 {
			if d, err := dlna.ParseDevice(data); err == nil {
				device, on = d, true
			}
		}
		return device, on
	}
	s := &dlna.SSDP{
		Device: func() dlna.Device { d, _ := current(); return d },
		On:     func() bool { _, ok := current(); return ok },
		Port:   port,
	}
	if local != nil {
		s.Local = func(net.IP) net.IP { return local }
	}
	conn, err := net.ListenMulticastUDP("udp4", nil, dlna.Group)
	if err != nil {
		log.Fatalf("DLNA: UDP port 1900: %v", err)
	}
	log.Printf("DLNA: answering for %s at port %d", catalog, port)
	if err := s.Serve(conn, time.Minute); err != nil {
		log.Fatal(err)
	}
}
