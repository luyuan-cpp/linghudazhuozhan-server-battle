package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestWSAdmissionBeforeUpgrade(t *testing.T) {
	s := NewBattleServer("local-test")
	h := s.Handler()
	key := "open/192.0.2.10"
	for i := 0; i < 16; i++ {
		if !s.limits.Take(key, time.Now(), 4, 24, 16) {
			t.Fatal("unexpected admission failure")
		}
	}
	check := func(method, ip string, status int) {
		r := httptest.NewRequest(method, "/ws", nil)
		r.RemoteAddr = ip + ":1234"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s got %d want %d", method, ip, w.Code, status)
		}
	}
	check(http.MethodOptions, "192.0.2.10", http.StatusNoContent)
	check(http.MethodGet, "192.0.2.10", http.StatusTooManyRequests)
	check(http.MethodGet, "192.0.2.11", http.StatusUnauthorized)
	s.limits.Release(key)
	check(http.MethodGet, "192.0.2.10", http.StatusUnauthorized)
	check(http.MethodGet, "192.0.2.10", http.StatusUnauthorized)
}
