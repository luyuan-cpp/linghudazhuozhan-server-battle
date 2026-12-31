package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/luyuan-cpp/linghudazhuozhan-server-battle/internal/sim"
)

func TestModelGate(t *testing.T) {
	models := []modelInfo{{ID: "google/gemini:free", Created: 999}, {ID: "paid", Created: 500}, {ID: "older:free", Created: 1}, {ID: "latest:free", Created: 2}, {ID: "not-free:free", Created: 20, Pricing: map[string]string{"completion": "9"}}}
	p := provider{Model: "auto"}
	if chooseModel("router", p, models) != "latest:free" || chooseModel("priced", p, models) != "" {
		t.Fatal("wrong price or ranking")
	}
	p.Prefer = []string{"older:free"}
	if chooseModel("router", p, models) != "older:free" {
		t.Fatal("preference ignored")
	}
	if allowedDirect("https://openrouter.ai/api/v1/chat/completions", "paid") || allowedDirect("http://localhost:9001", "gemini-3") || allowedDirect("https://untrusted.invalid", "ok:free") {
		t.Fatal("unsupported model or endpoint")
	}
	if _, err := ParseDirective("<think>{\"aggression\":1}"); err == nil {
		t.Fatal("unclosed reasoning")
	}
}

func TestRegistryFallbackCooldownCacheAndHotReload(t *testing.T) {
	var hits, discover atomic.Int32
	limited := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1); w.WriteHeader(429) }))
	defer limited.Close()
	valid := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			discover.Add(1)
			_, _ = w.Write([]byte("{\"data\":[{\"id\":\"qwen\"},{\"id\":\"gemini\",\"created\":100}]}"))
			return
		}
		var q chatReq
		if json.NewDecoder(r.Body).Decode(&q) != nil || len(q.Messages) != 2 {
			t.Error("bad request")
			return
		}
		var digest sim.TacticalDigest
		if json.Unmarshal([]byte(q.Messages[1].Content), &digest) != nil || digest.RoomID != "" {
			t.Error("room leak")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": chatMessage{Role: "assistant", Content: "<think>{}</think><think>ignore</think>{\"callout\":\"" + q.Model + "\"}"}}}})
	}))
	defer valid.Close()
	path := filepath.Join(t.TempDir(), "providers.json")
	save := func(model string) {
		raw, _ := json.Marshal(map[string]any{"providers": []provider{{Endpoint: limited.URL, Model: "fixed"}, {Endpoint: valid.URL + "/v1/chat/completions", Model: model}}})
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	save("auto")
	d := NewDirector(LLMConfig{Registry: path, Timeout: time.Second})
	ask := func(want string) {
		got, err := d.Advise(context.Background(), sim.TacticalDigest{RoomID: "private"})
		if err != nil || got.Callout != want || d.Model() != want {
			t.Fatalf("want %s: %+v %v", want, got, err)
		}
	}
	ask("qwen")
	ask("qwen")
	if hits.Load() != 1 || discover.Load() != 1 {
		t.Fatal("cooldown or cache missed")
	}
	save("updated")
	ask("updated")
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Advise(context.Background(), sim.TacticalDigest{}); err == nil {
		t.Fatal("invalid registry used")
	}
}
