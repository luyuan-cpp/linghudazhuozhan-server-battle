package sim

import (
	"testing"
	"time"

	"github.com/luyuan-cpp/linghudazhuozhan-server-battle/internal/protocol"
)

func tacticalRoom() *RoomEngine {
	return NewRoomEngine(protocol.CreateRoomReq{RoomID: "test", Mode: "classic_pvp", Players: []protocol.CreateRoomPlayer{{UserID: "u", TeamID: 1}}})
}

func TestStaleAdviceIsSilent(t *testing.T) {
	for name, mutate := range map[string]func(*RoomEngine, *TacticalDigest){
		"expired":    func(e *RoomEngine, d *TacticalDigest) { d.guard.sampled = time.Now().Add(-tacticalTTL) },
		"delayed":    func(e *RoomEngine, d *TacticalDigest) { e.Tick += 18 * TickRateHz },
		"wrong room": func(e *RoomEngine, d *TacticalDigest) { d.RoomID = "other" },
		"wave":       func(e *RoomEngine, d *TacticalDigest) { e.Wave++ },
		"boss":       func(e *RoomEngine, d *TacticalDigest) { e.boss.Enraged = true },
		"trapped":    func(e *RoomEngine, d *TacticalDigest) { e.players[0].State = "trapped" },
		"bun":        func(e *RoomEngine, d *TacticalDigest) { e.players[0].CarryingBun = true },
		"score":      func(e *RoomEngine, d *TacticalDigest) { e.Team2Score++ },
		"end":        func(e *RoomEngine, d *TacticalDigest) { e.Phase = "finished" },
	} {
		t.Run(name, func(t *testing.T) {
			e := tacticalRoom()
			d := e.BuildTacticalDigest()
			mutate(e, &d)
			if e.ApplyIfCurrent(d, TacticalDirective{Aggression: 1, Callout: "stale"}) || e.llmCalloutCD != 0 || e.tactical != nil {
				t.Fatal("stale advice applied")
			}
		})
	}
}

func TestTacticsExpireFromSampleAndRestoreOriginalWeights(t *testing.T) {
	e := tacticalRoom()
	b := e.players[1]
	original := b.BotAggression
	d := e.BuildTacticalDigest()
	e.Tick = 40
	if !e.ApplyIfCurrent(d, TacticalDirective{Aggression: 1}) || b.BotAggression != 1 {
		t.Fatal("fresh strategy rejected")
	}
	next := e.BuildTacticalDigest()
	next.guard.sampled = d.guard.sampled.Add(time.Millisecond)
	if !e.ApplyIfCurrent(next, TacticalDirective{Aggression: .2}) || e.ApplyIfCurrent(d, TacticalDirective{Aggression: 1}) {
		t.Fatal("order")
	}
	e.Tick = next.guard.tick + 18*TickRateHz - 1
	e.Step()
	if b.BotAggression != original || e.tactical != nil {
		t.Fatal("stale settings persisted")
	}
}
