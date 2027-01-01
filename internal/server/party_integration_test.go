package server

import (
	"net"
	"net/http"
	"os"
	"testing"
	"time"
)

// Opt-in acceptance fixture for two independent live clients. The harness owns the
// marker and removes it after both peers have seen the final frame.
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
	observed := false
	for {
		select {
		case err := <-stopped:
			t.Fatal(err)
		case <-time.After(100 * time.Millisecond):
		}
		s.mu.Lock()
		for _, room := range s.rooms {
			room.mu.Lock()
			observed = observed || len(room.conns) >= 2
			room.mu.Unlock()
		}
		s.mu.Unlock()
		if _, err := os.Stat(marker); os.IsNotExist(err) {
			break
		}
	}
	if !observed {
		t.Fatal("no concurrent peers")
	}
}
