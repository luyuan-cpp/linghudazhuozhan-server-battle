package quota

import (
	"net/http/httptest"
	"testing"
	"time"
)

func TestBurstInflightAndRefill(t *testing.T) {
	var tab Table
	now := time.Now()
	if !tab.Take("ip", now, 2, 2, 1) || tab.Take("ip", now, 2, 2, 1) {
		t.Fatal("inflight cap")
	}
	tab.Release("ip")
	if !tab.Take("ip", now, 2, 2, 1) {
		t.Fatal("slot not released")
	}
	tab.Release("ip")
	if tab.Take("ip", now, 2, 2, 1) || tab.Take("ip", now.Add(499*time.Millisecond), 2, 2, 1) || !tab.Take("ip", now.Add(time.Second/2), 2, 2, 1) {
		t.Fatal("refill")
	}
	if !tab.Take("other", now.Add(3*time.Minute), 2, 2, 1) || tab.Take("ip", now.Add(3*time.Minute), 2, 2, 1) {
		t.Fatal("active bucket evicted")
	}
}
func TestIP(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "[::1]:8123"
	req.Header.Set("X-Real-IP", "192.0.2.1")
	t.Setenv("LH_TRUSTED_PROXY_IP", "")
	if IP(req) != "::1" {
		t.Fatal("untrusted proxy")
	}
	t.Setenv("LH_TRUSTED_PROXY_IP", "::1")
	if IP(req) != "192.0.2.1" {
		t.Fatal("trusted proxy")
	}
}
