package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/luyuan-cpp/linghudazhuozhan-server-battle/internal/sim"
)

// Routes are scoped to loopback or a known host. Config contains no credentials.
type provider struct {
	Endpoint string
	Model    string
	KeyEnv   string
	Prefer   []string
}
type providerState struct {
	selected       string
	refresh, retry time.Time
}
type providerPool struct {
	mu       sync.Mutex
	revision string
	active   string
	routes   map[string]providerState
}

func (p *providerPool) model() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.active == "" {
		return "local-coach"
	}
	return p.active
}

func routeKind(endpoint string) string {
	u, err := url.Parse(endpoint)
	if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return ""
	}
	if (u.Scheme == "http" || u.Scheme == "https") && (u.Hostname() == "127.0.0.1" || u.Hostname() == "::1" || u.Hostname() == "localhost") {
		return "local"
	}
	switch endpoint {
	case "https://openrouter.ai/api/v1/chat/completions":
		return "router"
	case "https://api.groq.com/openai/v1/chat/completions", "https://api.cerebras.ai/v1/chat/completions", "https://api.siliconflow.cn/v1/chat/completions", "https://open.bigmodel.cn/api/paas/v4/chat/completions":
		return "priced"
	}
	return ""
}
func safeModel(id string) bool {
	name := strings.ToLower(id)
	return name != "" && name != "auto" && !strings.ContainsAny(name, " \r\n\t") && !strings.Contains(name, "gemini") && !strings.HasPrefix(name, "google/") && !strings.Contains(name, ":cloud") && !strings.HasSuffix(name, "-cloud")
}
func allowedDirect(endpoint, model string) bool {
	kind := routeKind(endpoint)
	return safeModel(model) && (kind == "local" || (kind == "router" && strings.HasSuffix(model, ":free")))
}

type modelInfo struct {
	ID      string
	Created int64
	Pricing map[string]string
}

func chooseModel(kind string, p provider, models []modelInfo) string {
	best := modelInfo{}
	rank := len(p.Prefer) + 1
	for _, m := range models {
		if !safeModel(m.ID) || (p.Model != "auto" && p.Model != m.ID) {
			continue
		}
		switch kind {
		case "router":
			if !strings.HasSuffix(m.ID, ":free") {
				continue
			}
		case "priced":
			// Missing cost metadata must never be interpreted as zero.
			if m.Pricing["prompt"] != "0" || m.Pricing["completion"] != "0" {
				continue
			}
		case "local":
		default:
			continue
		}
		if kind != "local" {
			paid := false
			for _, v := range m.Pricing {
				if v != "0" && v != "0.0" {
					paid = true
				}
			}
			if paid {
				continue
			}
		}
		idx := slices.Index(p.Prefer, m.ID)
		if idx < 0 {
			idx = len(p.Prefer)
		}
		if idx < rank || (idx == rank && (m.Created > best.Created || (m.Created == best.Created && m.ID > best.ID))) {
			rank, best = idx, m
		}
	}
	return best.ID
}

// The worker re-reads the small file on each decision, even when the mtime
// resolution would hide an atomic replacement. Network I/O never holds mu.
func (p *providerPool) load(path string) ([]provider, string, error) {
	raw, err := os.ReadFile(path)
	var cfg struct{ Providers []provider }
	if err != nil || len(raw) > 64<<10 || json.Unmarshal(raw, &cfg) != nil || len(cfg.Providers) > 8 {
		return nil, "", errors.New("invalid provider registry")
	}
	seen := make(map[string]bool)
	for _, item := range cfg.Providers {
		if seen[item.Endpoint] {
			return nil, "", errors.New("duplicate provider endpoint")
		}
		seen[item.Endpoint] = true
	}
	rev := string(raw)
	p.mu.Lock()
	defer p.mu.Unlock()
	if rev != p.revision {
		p.revision = rev
		p.routes = make(map[string]providerState)
		p.active = ""
	}
	return cfg.Providers, rev, nil
}

func (d *Director) discover(ctx context.Context, p provider, key, kind string) string {
	if allowedDirect(p.Endpoint, p.Model) {
		return p.Model
	}
	if !strings.HasSuffix(p.Endpoint, "/chat/completions") {
		return ""
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(p.Endpoint, "/chat/completions")+"/models", nil)
	if err != nil {
		return ""
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := d.client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	var available struct{ Data []modelInfo }
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&available) != nil {
		return ""
	}
	return chooseModel(kind, p, available.Data)
}

func (d *Director) adviseFromPool(ctx context.Context, digest sim.TacticalDigest) (sim.TacticalDirective, error) {
	pool := &d.pool
	list, revision, err := pool.load(d.cfg.Registry)
	if err != nil {
		return sim.TacticalDirective{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*d.cfg.Timeout)
	defer cancel()
	for _, p := range list {
		kind := routeKind(p.Endpoint)
		if kind == "" || ctx.Err() != nil || (p.Model != "auto" && !safeModel(p.Model)) {
			continue
		}
		var key string
		if kind != "local" {
			if !strings.HasPrefix(p.KeyEnv, "LH_AI_") {
				continue
			}
			key = strings.TrimSpace(os.Getenv(p.KeyEnv))
			if key == "" {
				continue
			}
		}
		pool.mu.Lock()
		if revision != pool.revision {
			pool.mu.Unlock()
			return sim.TacticalDirective{}, errors.New("registry changed")
		}
		state := pool.routes[p.Endpoint]
		pool.mu.Unlock()
		if time.Now().Before(state.retry) {
			continue
		}
		attempt, stop := context.WithTimeout(ctx, d.cfg.Timeout)
		if state.selected == "" || !time.Now().Before(state.refresh) {
			state.selected = d.discover(attempt, p, key, kind)
			state.refresh = time.Now().Add(5 * time.Minute)
		}
		var dir sim.TacticalDirective
		err = errors.New("no verified free model")
		if state.selected != "" {
			dir, err = d.query(attempt, digest, p.Endpoint, state.selected, key)
		}
		stop()
		if ctx.Err() != nil {
			return sim.TacticalDirective{}, ctx.Err()
		}
		pool.mu.Lock()
		if revision != pool.revision {
			pool.mu.Unlock()
			return sim.TacticalDirective{}, errors.New("registry changed")
		}
		if err != nil {
			state.retry = time.Now().Add(d.cfg.CircuitCool)
			state.selected = ""
		} else {
			pool.active = state.selected
		}
		pool.routes[p.Endpoint] = state
		pool.mu.Unlock()
		if err == nil {
			return dir, nil
		}
	}
	pool.mu.Lock()
	if pool.revision == revision {
		pool.active = ""
	}
	pool.mu.Unlock()
	return sim.TacticalDirective{}, errors.New("free routes unavailable")
}
