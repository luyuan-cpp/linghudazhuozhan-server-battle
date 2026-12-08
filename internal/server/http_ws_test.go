package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/luyuan-cpp/linghudazhuozhan-server-battle/internal/protocol"
)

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
