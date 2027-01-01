package sim

import (
	"github.com/luyuan-cpp/linghudazhuozhan-server-battle/internal/protocol"
	"testing"
)

func newSquad() *RoomEngine {
	e := NewRoomEngine(protocol.CreateRoomReq{RoomID: "test_squad", Mode: "classic_pvp", Affix: "chain_fire", Players: []protocol.CreateRoomPlayer{
		{UserID: "a", TeamID: 1}, {UserID: "b", TeamID: 2}, {UserID: "c", TeamID: 1}, {UserID: "d", TeamID: 2},
	}})
	for _, p := range e.players {
		e.SetConnected(p.UserID, true)
	}
	return e
}
func action(e *RoomEngine, id, cmd string, seq int) bool {
	return e.ApplyCommand(id, protocol.ClientCommand{Cmd: cmd, Seq: seq})
}

func TestSquadRelayAndCast(t *testing.T) {
	e := newSquad()
	a, b, c := e.players[0], e.players[1], e.players[2]
	if action(e, "a", "combo", 1) || action(e, "a", "rescue", 2) {
		t.Fatal("early action")
	}
	e.addFlameLocked(int(c.X), int(c.Y), "b")
	e.Step()
	if c.State != "trapped" || action(e, "b", "rescue", 1) {
		t.Fatal("enemy rescue")
	}
	c.BufferedCmd, c.BufferTTL = "use_needle", InputBufferS
	if !action(e, "a", "rescue", 3) || action(e, "a", "rescue", 3) || action(e, "a", "rescue", 4) {
		t.Fatal("rescue replay")
	}
	e.Step()
	if a.Rescues != 1 || a.Needles != 0 || c.Needles != 1 || c.State != "alive" || c.BufferedCmd != "" {
		t.Fatal("wrong needle spend or residual hit")
	}
	if !action(e, "a", "combo", 5) || action(e, "a", "combo", 6) || action(e, "b", "combo", 2) {
		t.Fatal("invalid invitation")
	}
	snap := e.Snapshot("snapshot")
	if snap.Players[0].ComboTicks != comboWindow || !snap.Players[2].ComboReady || snap.Players[2].ComboTicks != 0 {
		t.Fatal("missing invite")
	}
	e.grid[1][2], e.grid[1][3], e.grid[2][1], e.grid[3][1] = tileCrate, tileCrate, tileWall, tileCrate
	if !action(e, "c", "combo", 1) || action(e, "c", "combo", 2) || action(e, "a", "combo", 7) {
		t.Fatal("cast must be unique")
	}
	if e.grid[1][2] != tileEmpty || e.grid[1][3] != tileCrate || e.grid[3][1] != tileCrate {
		t.Fatal("ray passed through obstacle")
	}
	snap = e.Snapshot("snapshot")
	if !snap.Players[0].ComboUsed || !snap.Players[2].ComboUsed || snap.Players[1].ComboUsed || a.ShieldUntil != e.Tick+comboDuration || a.ShieldUntil != c.ShieldUntil || b.ShieldUntil != 0 {
		t.Fatal("wrong shield recipients")
	}
	e.addFlameLocked(int(a.X), int(a.Y), "b")
	for range comboDuration {
		e.Step()
	}
	if a.State != "alive" {
		t.Fatal("unshielded")
	}
	e.addFlameLocked(int(a.X), int(a.Y), "b")
	e.Step()
	if a.State != "trapped" {
		t.Fatal("permanent shield")
	}
}

func TestSquadInterruption(t *testing.T) {
	e := newSquad()
	for range comboCharge {
		e.Step()
	}
	if !action(e, "a", "combo", 1) {
		t.Fatal("not charged")
	}
	e.SetConnected("c", false)
	if action(e, "a", "combo", 2) || action(e, "c", "combo", 1) {
		t.Fatal("offline combo")
	}
	e.SetConnected("c", true)
	if !action(e, "c", "combo", 2) || e.powers[1].Used {
		t.Fatal("stale call")
	}
	for range comboWindow {
		e.Step()
	}
	if !action(e, "a", "combo", 3) || e.powers[1].Used {
		t.Fatal("late response")
	}
	c := e.players[2]
	e.addFlameLocked(int(c.X), int(c.Y), "b")
	e.Step()
	if action(e, "c", "combo", 3) || e.powers[1].Caller != "" {
		t.Fatal("trapped responder")
	}
	e.players[0].Needles = 0
	if action(e, "a", "rescue", 4) {
		t.Fatal("free remote rescue")
	}
	e.flames = nil
	e.players[0].X, e.players[0].Y = c.X, c.Y
	e.Step()
	if c.State != "alive" || e.players[0].Rescues != 1 {
		t.Fatal("contact rescue")
	}
	action(e, "c", "resign", 4)
	if action(e, "a", "combo", 5) || action(e, "a", "rescue", 6) {
		t.Fatal("dead partner")
	}
}

func TestNoSquadActionsInDuel(t *testing.T) {
	e := NewRoomEngine(protocol.CreateRoomReq{RoomID: "duel", Mode: "classic_pvp", Players: []protocol.CreateRoomPlayer{{UserID: "a", TeamID: 1}, {UserID: "b", TeamID: 2}}})
	e.SetConnected("a", true)
	e.Tick = comboCharge
	if e.squad || action(e, "a", "combo", 1) || action(e, "a", "rescue", 2) {
		t.Fatal("duel acquired team skills")
	}
}
