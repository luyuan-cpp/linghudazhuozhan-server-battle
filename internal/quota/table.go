package quota

import (
	"net"
	"net/http"
	"os"
	"sync"
	"time"
)

type bucket struct {
	updated time.Time
	tokens  float64
	active  int
}

// A process-local token bucket table. Idle entries expire, live connections
// remain counted, and high cardinality cannot grow this table without bound.
type Table struct {
	mu      sync.Mutex
	entries map[string]*bucket
	sweep   time.Time
}

func (t *Table) Take(key string, now time.Time, rate, burst float64, maxActive int) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.entries == nil {
		t.entries = make(map[string]*bucket)
	}
	if !now.Before(t.sweep) {
		for k, v := range t.entries {
			if v.active == 0 && now.Sub(v.updated) > 2*time.Minute {
				delete(t.entries, k)
			}
		}
		t.sweep = now.Add(time.Minute)
	}
	b := t.entries[key]
	if b == nil {
		if len(t.entries) >= 32768 {
			return false
		}
		b = &bucket{updated: now, tokens: burst}
		t.entries[key] = b
	}
	if now.After(b.updated) {
		b.tokens = min(burst, b.tokens+now.Sub(b.updated).Seconds()*rate)
		b.updated = now
	}
	if b.tokens < 1 || (maxActive > 0 && b.active >= maxActive) {
		return false
	}
	b.tokens--
	if maxActive > 0 {
		b.active++
	}
	return true
}
func (t *Table) Release(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if b := t.entries[key]; b != nil && b.active > 0 {
		b.active--
	}
}

// Only use an overwritten X-Real-IP from the explicitly trusted proxy.
func IP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if proxy := net.ParseIP(os.Getenv("LH_TRUSTED_PROXY_IP")); proxy != nil && proxy.Equal(net.ParseIP(host)) {
		if ip := net.ParseIP(r.Header.Get("X-Real-IP")); ip != nil {
			return ip.String()
		}
	}
	return host
}
