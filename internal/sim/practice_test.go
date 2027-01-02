package sim

import (
	"reflect"
	"testing"

	"github.com/luyuan-cpp/linghudazhuozhan-server-battle/internal/protocol"
)

func trainingRequest() protocol.CreateRoomReq {
	return protocol.CreateRoomReq{RoomID: "r1", Mode: "classic_pvp", Affix: "chain_fire", BotDifficulty: "master",
		Practice: &protocol.PracticeRules{Code: "812431", Persona: "trickster", Seconds: 90},
		Players:  []protocol.CreateRoomPlayer{{UserID: "a", TeamID: 1}}}
}

func TestPracticeSeedAndBoundaries(t *testing.T) {
	req := trainingRequest()
	a := NewRoomEngine(req)
	req.RoomID = "r2"
	b := NewRoomEngine(req)
	if !ValidPractice(req) || len(a.players) != 2 || a.AllowsAdvisor() || a.players[1].BotPersona != "trickster" || a.RemainingSec != 90 || a.players[1].Power != a.players[0].Power {
		t.Fatal("practice defaults")
	}
	for i := 0; i < 180; i++ {
		a.Step()
		b.Step()
		if a.rng != b.rng || a.grid != b.grid || !reflect.DeepEqual(a.Snapshot("check").Players, b.Snapshot("check").Players) {
			t.Fatalf("replay diverged at tick %d", i)
		}
	}
	for _, ev := range a.Snapshot("check").Events {
		if ev.Kind == "ai_callout" || ev.Kind == "emote" {
			t.Fatal("banter disabled")
		}
	}
	for _, mutate := range []func(*protocol.CreateRoomReq){
		func(r *protocol.CreateRoomReq) { r.Practice.Seconds = 61 },
		func(r *protocol.CreateRoomReq) { r.Practice.Persona = "partner" },
		func(r *protocol.CreateRoomReq) { r.Practice.Code = "10abc3" },
		func(r *protocol.CreateRoomReq) { r.Players[0].TeamID = 2 },
		func(r *protocol.CreateRoomReq) { r.BotDifficulty = "bad" },
		func(r *protocol.CreateRoomReq) { r.SecondaryAffix = "treasure_drop" },
	} {
		v := trainingRequest()
		mutate(&v)
		if ValidPractice(v) {
			t.Fatal("invalid preset")
		}
	}
}

func TestPracticeSymmetryAndChoice(t *testing.T) {
	for i, persona := range []string{"rusher", "farmer", "trickster"} {
		req := trainingRequest()
		req.Practice.Persona = persona
		req.Practice.Seconds = 60 + 30*i
		req.BotDifficulty = []string{"casual", "normal", "master"}[i]
		room := NewRoomEngine(req)
		s := room.Snapshot("init")
		if s.ChallengeCode != req.Practice.Code || s.Players[1].Persona != persona || s.BotDifficulty != req.BotDifficulty || int(s.RemainingSec) != req.Practice.Seconds {
			t.Fatal("template not applied")
		}
		for y, row := range room.grid {
			for x, tile := range row {
				if tile != room.grid[GridH-1-y][GridW-1-x] || (isSpawnSafe(x, y) && tile == tileCrate) {
					t.Fatal("unequal exits")
				}
			}
		}
	}
}

func TestPracticeBotPair(t *testing.T) {
	req := trainingRequest()
	req.Players = append(req.Players, protocol.CreateRoomPlayer{UserID: "b", TeamID: 1})
	req.Practice.Banter = true
	req.Practice.Advisor = true
	e := NewRoomEngine(req)
	if len(e.players) != 4 || !e.squad || !e.AllowsAdvisor() {
		t.Fatal("missing team")
	}
	for _, p := range e.players {
		if p.IsBot != (p.Y > 6) || p.IsBot != (p.TeamID == 2) {
			t.Fatal("bad spawn")
		}
	}
	for i := 0; i < 32; i++ {
		e.Step()
	}
	found := false
	for _, ev := range e.Snapshot("check").Events {
		found = found || ev.Kind == "ai_callout"
	}
	if !found {
		t.Fatal("no greeting")
	}
	a, b := e.players[2], e.players[3]
	a.State, b.State = "alive", "trapped"
	b.TrappedSec = TrappedTTL
	e.coordinateBotsLocked(a, true)
	if b.State != "trapped" {
		t.Fatal("instant response")
	}
	b.TrappedSec -= 0.5
	e.coordinateBotsLocked(a, true)
	if b.State != "alive" || a.Needles != 0 || a.Rescues != 1 {
		t.Fatal("rescue")
	}
	e.coordinateBotsLocked(a, true)
	e.coordinateBotsLocked(b, true)
	if e.powers[2].Used || e.powers[2].Caller != a.UserID {
		t.Fatal("instant combo")
	}
	e.Tick += 10
	e.coordinateBotsLocked(b, true)
	if !e.powers[2].Used || a.ShieldUntil != e.Tick+comboDuration || b.ShieldUntil != a.ShieldUntil {
		t.Fatal("combo")
	}
}
