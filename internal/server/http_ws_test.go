package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/luyuan-cpp/linghudazhuozhan-server-battle/internal/ai"
	"github.com/luyuan-cpp/linghudazhuozhan-server-battle/internal/protocol"
)

func TestHealthAndSlowBrainNonBlockingIntegration(t *testing.T) {
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"persona\":\"rusher\",\"aggression\":0.88,\"farm_bias\":0.35,\"trap_bias\":0.8,\"rescue_bias\":0.7,\"emote\":\"cheer\",\"callout\":\"道友接招！\"}"}}]}`))
	}))
	defer mockLLM.Close()

	secret := "unit-test-strong-secret-key-123456"
	srv := NewBattleServer(secret)
	srv.SetDirector(ai.NewDirector(ai.LLMConfig{
		Endpoint: mockLLM.URL,
		Model:    "ollama-qwen2.5-3b",
		Interval: 100 * time.Millisecond,
		Timeout:  time.Second,
	}))
	h := srv.Handler()

	recH := httptest.NewRecorder()
	h.ServeHTTP(recH, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if recH.Code != http.StatusOK {
		t.Fatalf("expected 200 healthz, got %d", recH.Code)
	}
	var health struct {
		OK                 bool   `json:"ok"`
		LLMDirectorEnabled bool   `json:"llm_director_enabled"`
		LLMModel           string `json:"llm_model"`
	}
	if err := json.Unmarshal(recH.Body.Bytes(), &health); err != nil || !health.LLMDirectorEnabled || health.LLMModel != "ollama-qwen2.5-3b" {
		t.Fatalf("unexpected healthz response: %s", recH.Body.String())
	}

	body, _ := json.Marshal(protocol.CreateRoomReq{
		RoomID:  "room_llm_async",
		Mode:    "classic_pvp",
		Players: []protocol.CreateRoomPlayer{{UserID: "u1", HeroID: "guan_yu", TeamID: 1}},
	})
	reqCreate := httptest.NewRequest(http.MethodPost, "/internal/rooms/create", bytes.NewReader(body))
	reqCreate.Header.Set("X-LH-Signature", protocol.SignBytes(secret, body))
	recCreate := httptest.NewRecorder()
	h.ServeHTTP(recCreate, reqCreate)
	if recCreate.Code != http.StatusOK {
		t.Fatalf("create room failed: %d", recCreate.Code)
	}

	// Wait briefly for room loop to dispatch async slow-brain directive without blocking 20Hz loop.
	deadline := time.Now().Add(2 * time.Second)
	gotCallout := false
	for time.Now().Before(deadline) {
		srv.mu.RLock()
		rs := srv.rooms["room_llm_async"]
		srv.mu.RUnlock()
		if rs != nil {
			snap := rs.engine.Snapshot("snapshot")
			for _, ev := range snap.Events {
				if ev.Kind == "ai_callout" && ev.Detail == "道友接招！" {
					gotCallout = true
					break
				}
			}
			if gotCallout {
				rs.closeStop()
				break
			}
		}
		time.Sleep(40 * time.Millisecond)
	}
	if !gotCallout {
		t.Fatalf("expected async slow-brain LLM director to apply directive to active battle room")
	}
}

func TestCORSAndCreateRoomSignatureGuard(t *testing.T) {
	secret := "unit-test-strong-secret-key-123456"
	srv := NewBattleServer(secret)
	h := srv.Handler()

	// CORS preflight
	reqOpt := httptest.NewRequest(http.MethodOptions, "/internal/rooms/create", nil)
	recOpt := httptest.NewRecorder()
	h.ServeHTTP(recOpt, reqOpt)
	if recOpt.Code != http.StatusNoContent || recOpt.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("expected CORS 204, got code=%d origin=%q", recOpt.Code, recOpt.Header().Get("Access-Control-Allow-Origin"))
	}

	// Reject unsigned create room
	body, _ := json.Marshal(protocol.CreateRoomReq{
		RoomID:  "room_test_1",
		Mode:    "classic_pvp",
		Players: []protocol.CreateRoomPlayer{{UserID: "u1", HeroID: "guan_yu", TeamID: 1}},
	})
	reqBad := httptest.NewRequest(http.MethodPost, "/internal/rooms/create", bytes.NewReader(body))
	recBad := httptest.NewRecorder()
	h.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on missing signature, got %d", recBad.Code)
	}

	// Accept signed create room
	reqOK := httptest.NewRequest(http.MethodPost, "/internal/rooms/create", bytes.NewReader(body))
	reqOK.Header.Set("X-LH-Signature", protocol.SignBytes(secret, body))
	recOK := httptest.NewRecorder()
	h.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusOK {
		t.Fatalf("expected 200 on signed create room, got %d body=%s", recOK.Code, recOK.Body.String())
	}

	// Ticket roundtrip
	tk, err := protocol.SignTicket(secret, protocol.TicketClaims{
		RoomID:  "room_test_1",
		UserID:  "u1",
		HeroID:  "guan_yu",
		TeamID:  1,
		ExpUnix: time.Now().Add(time.Minute).Unix(),
	})
	if err != nil {
		t.Fatal(err)
	}
	claims, err := protocol.VerifyTicket(secret, tk, time.Now())
	if err != nil || claims.UserID != "u1" {
		t.Fatalf("ticket verification failed: err=%v claims=%+v", err, claims)
	}
}

func TestNonBlockingBroadcastDropsStaleFramesForSlowConsumer(t *testing.T) {
	cs := &clientSession{
		sendCh: make(chan []byte, 4),
		done:   make(chan struct{}),
	}
	defer close(cs.done)
	for i := 0; i < 10; i++ {
		cs.enqueueLatest([]byte{byte('0' + i)}, false)
	}
	if len(cs.sendCh) != 4 {
		t.Fatalf("expected bounded queue size 4, got %d", len(cs.sendCh))
	}
	// Latest frame ('9') must be retained and enqueueLatest must never block.
	var last byte
	for len(cs.sendCh) > 0 {
		b := <-cs.sendCh
		last = b[0]
	}
	if last != '9' {
		t.Fatalf("expected latest frame '9' preserved, got %q", last)
	}
}
