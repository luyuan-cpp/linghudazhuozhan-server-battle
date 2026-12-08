package sim

import (
	"testing"

	"github.com/luyuan-cpp/linghudazhuozhan-server-battle/internal/protocol"
)

func TestHeroFairnessIdenticalBaseStats(t *testing.T) {
	eng := NewRoomEngine(protocol.CreateRoomReq{
		RoomID: "r_fair",
		Mode:   "classic_pvp",
		Affix:  "standard",
		Players: []protocol.CreateRoomPlayer{
			{UserID: "u1", HeroID: "guan_yu", BubbleSkinID: "1189", TeamID: 1},
			{UserID: "u2", HeroID: "lin_chong", BubbleSkinID: "1445", TeamID: 2},
			{UserID: "u3", HeroID: "sun_wukong", TeamID: 1},
			{UserID: "u4", HeroID: "zhao_yun", TeamID: 2},
		},
	})
	snap := eng.Snapshot("snapshot")
	if len(snap.Players) != 4 {
		t.Fatalf("expected 4 players, got %d", len(snap.Players))
	}
	ref := snap.Players[0]
	for _, p := range snap.Players[1:] {
		if p.Speed != ref.Speed || p.MaxBubbles != ref.MaxBubbles || p.Power != ref.Power || p.Needles != ref.Needles {
			t.Fatalf("0-P2W violation: hero %s stats differ from %s: %+v vs %+v", p.HeroID, ref.HeroID, p, ref)
		}
	}
	if snap.Players[0].BubbleSkinID != "1189" || snap.Players[1].BubbleSkinID != "1445" {
		t.Fatalf("cosmetic bubble skins not propagated cleanly")
	}
}

func TestBubbleDetonationTrapAndNeedleEscape(t *testing.T) {
	eng := NewRoomEngine(protocol.CreateRoomReq{
		RoomID: "r_needle",
		Mode:   "classic_pvp",
		Affix:  "chain_fire",
		Players: []protocol.CreateRoomPlayer{
			{UserID: "u1", HeroID: "guan_yu", TeamID: 1},
			{UserID: "u2", HeroID: "zhao_yun", TeamID: 2},
		},
	})
	eng.ApplyCommand("u1", protocol.ClientCommand{Cmd: "place_bubble", Seq: 1})
	// Advance past 2.1s fuse in chain_fire affix (45 ticks = 2.25s).
	for i := 0; i < 46; i++ {
		eng.Step()
	}
	snap := eng.Snapshot("snapshot")
	var u1 protocol.PlayerSnapshot
	for _, p := range snap.Players {
		if p.UserID == "u1" {
			u1 = p
		}
	}
	if u1.State != "trapped" {
		t.Fatalf("expected u1 trapped after own bubble detonation, got %s", u1.State)
	}
	eng.ApplyCommand("u1", protocol.ClientCommand{Cmd: "use_needle", Seq: 2})
	snap2 := eng.Snapshot("snapshot")
	for _, p := range snap2.Players {
		if p.UserID == "u1" && p.State != "alive" {
			t.Fatalf("expected u1 alive after needle escape, got %s", p.State)
		}
	}
}

func TestCoopExpeditionWavesAndDragonLanternBoss(t *testing.T) {
	eng := NewRoomEngine(protocol.CreateRoomReq{
		RoomID: "r_coop",
		Mode:   "coop_expedition",
		Players: []protocol.CreateRoomPlayer{
			{UserID: "u1", HeroID: "sun_wukong", TeamID: 1},
		},
	})
	snap := eng.Snapshot("snapshot")
	if snap.Wave != 1 || len(snap.Minions) == 0 || !snap.Minions[0].HasSecondaryCoat {
		t.Fatalf("expected wave 1 dew_jade_slime with d48dead2 secondary coat, got %+v", snap.Minions)
	}
	// Clear wave 1 & wave 2 minions to trigger wave 3 Boss arrival.
	eng.mu.Lock()
	eng.minions = nil
	eng.mu.Unlock()
	eng.Step()
	if eng.Wave != 2 {
		t.Fatalf("expected wave 2, got %d", eng.Wave)
	}
	eng.mu.Lock()
	eng.minions = nil
	eng.mu.Unlock()
	eng.Step()
	snapBoss := eng.Snapshot("snapshot")
	if snapBoss.Wave != 3 || !snapBoss.Boss.Active || snapBoss.Boss.ID != "dragon_lantern_beast" || snapBoss.Boss.Phase != "arrival" {
		t.Fatalf("expected wave 3 dragon_lantern_beast arrival, got %+v", snapBoss.Boss)
	}
	// Defeat boss and verify settlement once.
	eng.mu.Lock()
	eng.boss.Phase = "defeat"
	eng.boss.PhaseSec = 0.01
	eng.mu.Unlock()
	if !eng.Step() {
		t.Fatalf("expected match finish after boss defeat")
	}
	settle, ok := eng.BuildSettlementOnce()
	if !ok || settle.WinnerTeam != 1 || len(settle.Players) != 1 || !settle.Players[0].Won {
		t.Fatalf("unexpected settlement: ok=%v payload=%+v", ok, settle)
	}
	if _, again := eng.BuildSettlementOnce(); again {
		t.Fatalf("BuildSettlementOnce must be idempotent")
	}
}

func TestBubbleKickAndBoxPushAndTriggerElements(t *testing.T) {
	eng := NewRoomEngine(protocol.CreateRoomReq{
		RoomID: "r_modes",
		Mode:   "box_push",
		Players: []protocol.CreateRoomPlayer{
			{UserID: "u1", HeroID: "lin_chong", TeamID: 1},
		},
	})
	snap := eng.Snapshot("snapshot")
	if len(snap.Triggers) != 4 {
		t.Fatalf("expected 4 d48dead2 map trigger elements, got %d", len(snap.Triggers))
	}
	// Place a pushable crate directly east of u1 (2,1) and verify push moves it to (3,1).
	eng.mu.Lock()
	eng.grid[1][2] = tileCrate
	eng.grid[1][3] = tileEmpty
	eng.byUser["u1"].Facing = "E"
	eng.mu.Unlock()
	eng.ApplyCommand("u1", protocol.ClientCommand{Cmd: "push_box", Seq: 1})
	if eng.grid[1][2] != tileEmpty || eng.grid[1][3] != tileCrate {
		t.Fatalf("expected box pushed from (2,1) to (3,1)")
	}
}

func TestResignTransitionsToFinishedAndSignalsStep(t *testing.T) {
	eng := NewRoomEngine(protocol.CreateRoomReq{
		RoomID: "r_resign",
		Mode:   "classic_pvp",
		Players: []protocol.CreateRoomPlayer{
			{UserID: "u1", HeroID: "guan_yu", TeamID: 1},
		},
	})
	eng.ApplyCommand("u1", protocol.ClientCommand{Cmd: "resign", Seq: 1})
	if !eng.Step() {
		t.Fatalf("Step() must return true after resign finishes the match so settlement fires")
	}
	if _, ok := eng.BuildSettlementOnce(); !ok {
		t.Fatalf("BuildSettlementOnce must succeed after resign")
	}
}
