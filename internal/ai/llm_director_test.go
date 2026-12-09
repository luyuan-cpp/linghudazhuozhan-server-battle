package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/luyuan-cpp/linghudazhuozhan-server-battle/internal/sim"
)

func TestDirectorOpenAICompatibleFreeLLMAndThinkFenceParsing(t *testing.T) {
	var authHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{
					"message": map[string]string{
						"content": "<think>玩家一直在角落发育，切拉扯型去卡中路</think>\n```json\n{\"persona\":\"trickster\",\"aggression\":0.78,\"farm_bias\":0.42,\"trap_bias\":0.9,\"rescue_bias\":0.8,\"boss_tactic\":\"flank_pressure\",\"emote\":\"smirk\",\"callout\":\"中路见真章！\"}\n```",
					},
				},
			},
		})
	}))
	defer srv.Close()

	dir := NewDirector(LLMConfig{
		Endpoint: srv.URL,
		Model:    "qwen2.5:3b",
		APIKey:   "free-tier-test-key",
		Interval: 4 * time.Second,
		Timeout:  2 * time.Second,
	})
	if !dir.Enabled() {
		t.Fatal("expected director enabled")
	}

	got, err := dir.Advise(context.Background(), sim.TacticalDigest{
		RoomID:       "r_1",
		Mode:         "classic_pvp",
		RemainingSec: 120,
		HumanStyle:   "cautious_defensive",
		HasBots:      true,
	})
	if err != nil {
		t.Fatalf("Advise failed: %v", err)
	}
	if authHeader != "Bearer free-tier-test-key" {
		t.Fatalf("expected Bearer auth header, got %q", authHeader)
	}
	if got.Persona != "trickster" || got.BossTactic != "flank_pressure" || got.Callout != "中路见真章！" {
		t.Fatalf("unexpected directive: %+v", got)
	}
}

func TestDirectorCircuitBreakerOpensAfterConsecutiveFailures(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()

	dir := NewDirector(LLMConfig{
		Endpoint:    srv.URL,
		Model:       "glm-4-flash",
		Timeout:     500 * time.Millisecond,
		CircuitCool: 20 * time.Second,
	})
	digest := sim.TacticalDigest{RoomID: "r_429", Mode: "classic_pvp", HasBots: true}

	for i := 0; i < 3; i++ {
		if _, err := dir.Advise(context.Background(), digest); err == nil {
			t.Fatalf("expected error on 429 attempt %d", i+1)
		}
	}
	if !dir.CircuitOpen(time.Now()) {
		t.Fatalf("expected circuit breaker to open after 3 failures")
	}
	// 4th call must short-circuit without hitting upstream again.
	_, _ = dir.Advise(context.Background(), digest)
	if hits.Load() != 3 {
		t.Fatalf("expected 3 upstream hits before circuit open, got %d", hits.Load())
	}
}

func TestDirectorDisabledByDefaultWhenUnconfigured(t *testing.T) {
	dir := NewDirector(LLMConfig{})
	if dir.Enabled() {
		t.Fatal("expected unconfigured director to remain disabled")
	}
}
