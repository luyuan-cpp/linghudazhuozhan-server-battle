package server

import (
	"net"
	"net/http"
	"os"
	"testing"
	"time"
)

// Loopback acceptance fixture. Only the test process can request a transport drop.
func TestLiveParty(t *testing.T) {
	marker := os.Getenv("LH_PARTY_TEST_MARKER")
	if marker == "" {
		t.Skip("requires a live pair of clients")
	}
	secret := os.Getenv("LH_PARTY_TEST_SECRET")
	if len(secret) < 24 {
		t.Fatal("missing ephemeral test secret")
	}
	s := NewBattleServer(secret)
	s.SetDirector(nil)
	listener, err := net.Listen("tcp", "127.0.0.1:19500")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second}
	defer srv.Close()
	stopped := make(chan error, 1)
	go func() { stopped <- srv.Serve(listener) }()
	four := os.Getenv("LH_PARTY_FOUR") == "1"
	observed, disconnected, rejoined := false, "", false
	for {
		select {
		case err := <-stopped:
			t.Fatal(err)
		case <-time.After(100 * time.Millisecond):
		}
		var drop *clientSession
		var target []byte
		if four && disconnected == "" {
			target, _ = os.ReadFile(marker + ".drop")
		}
		s.mu.Lock()
		for _, room := range s.rooms {
			room.mu.Lock()
			if four {
				observed = observed || len(room.conns) == 4
				if len(target) > 0 && room.conns[string(target)] != nil {
					disconnected = string(target)
					drop = room.conns[disconnected]
				} else if disconnected != "" && room.conns[disconnected] != nil && len(room.conns) == 4 {
					rejoined = true
				}
			} else {
				observed = observed || len(room.conns) >= 2
			}
			room.mu.Unlock()
		}
		s.mu.Unlock()
		if drop != nil {
			drop.close()
		}
		if _, err := os.Stat(marker); os.IsNotExist(err) {
			break
		}
	}
	if four && !rejoined {
		t.Fatal("no full squad after transport loss")
	}
	if !observed {
		t.Fatal("no concurrent peers")
	}
}
