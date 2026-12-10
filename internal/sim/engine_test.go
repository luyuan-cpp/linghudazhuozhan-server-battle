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

func TestDualAffixZeroP2WMountVisualBondRescueAndCoopReviveGuard(t *testing.T) {
	// 1) Dual symmetric affix + full cosmetics on u1 vs bare free u2: stats MUST be identical.
	eng := NewRoomEngine(protocol.CreateRoomReq{
		RoomID:           "r_fair_ext",
		Mode:             "classic_pvp",
		Affix:            "speed_festival",
		SecondaryAffix:   "chain_fire",
		GoldenDuelActive: true,
		PublicDuelTitle:  "华山论泡",
		Players: []protocol.CreateRoomPlayer{
			{
				UserID:         "u1",
				HeroID:         "guan_yu",
				BubbleSkinID:   "1445",
				CompanionID:    "companion_jade_panda",
				CompanionStage: 2,
				MountSkinID:    "mount_golden_pumpkin_cart",
				DyeID:          "dye_vermilion_gold",
				SwornPartnerID: "u3",
				TeamID:         1,
			},
			{UserID: "u2", HeroID: "zhao_yun", TeamID: 2},
		},
	})
	snap := eng.Snapshot("snapshot")
	if snap.SecondaryAffix != "chain_fire" || !snap.GoldenDuelActive || snap.PublicDuelTitle != "华山论泡" {
		t.Fatalf("dual affix / golden duel metadata missing: %+v", snap)
	}
	if snap.Players[0].Speed != snap.Players[1].Speed || snap.Players[0].Power != snap.Players[1].Power || snap.Players[0].Needles != snap.Players[1].Needles {
		t.Fatalf("0-P2W violation under dual affix + full cosmetics: %+v vs %+v", snap.Players[0], snap.Players[1])
	}

	// Speed pickup activates MountVisualActive for u1 while granting identical speed to u2.
	eng.mu.Lock()
	eng.pickups = append(eng.pickups,
		&pickupState{ID: 901, GridX: 1, GridY: 1, Kind: "speed"},
		&pickupState{ID: 902, GridX: GridW - 2, GridY: GridH - 2, Kind: "speed"},
	)
	eng.mu.Unlock()
	eng.Step()
	snapAfterPickup := eng.Snapshot("snapshot")
	if !snapAfterPickup.Players[0].MountVisualActive || snapAfterPickup.Players[1].MountVisualActive {
		t.Fatalf("expected MountVisualActive only for cosmetic owner u1, got p0=%v p1=%v",
			snapAfterPickup.Players[0].MountVisualActive, snapAfterPickup.Players[1].MountVisualActive)
	}
	if snapAfterPickup.Players[0].Speed != snapAfterPickup.Players[1].Speed {
		t.Fatalf("mount skin must grant 0 extra speed: p0=%v p1=%v", snapAfterPickup.Players[0].Speed, snapAfterPickup.Players[1].Speed)
	}

	// coop_revive MUST be ignored in PVP!
	eng.mu.Lock()
	eng.byUser["u1"].State = "dead"
	eng.mu.Unlock()
	eng.ApplyCommand("u1", protocol.ClientCommand{Cmd: "coop_revive", Seq: 5})
	if eng.byUser["u1"].State != "dead" {
		t.Fatalf("coop_revive MUST NOT revive players in PVP mode")
	}

	// 2) Co-op chapter 2 + sworn bond rescue + single-use coop_revive + firework cap (5)
	coop := NewRoomEngine(protocol.CreateRoomReq{
		RoomID:            "r_coop_ch2",
		Mode:              "coop_expedition",
		ExpeditionChapter: "ch2_clockwork_kiln",
		Players: []protocol.CreateRoomPlayer{
			{UserID: "p1", HeroID: "sun_wukong", CompanionID: "companion_jade_panda", SwornPartnerID: "p2", TeamID: 1},
			{UserID: "p2", HeroID: "lin_chong", SwornPartnerID: "p1", TeamID: 1},
		},
	})
	// Place p1 next to trapped p2 -> bond_rescue event
	coop.mu.Lock()
	coop.byUser["p1"].X, coop.byUser["p1"].Y = 2.5, 2.5
	coop.byUser["p2"].X, coop.byUser["p2"].Y = 2.7, 2.5
	coop.byUser["p2"].State = "trapped"
	coop.byUser["p2"].TrappedSec = 3.0
	coop.mu.Unlock()
	coop.Step()
	if coop.byUser["p2"].State != "alive" || coop.byUser["p1"].BondRescues != 1 {
		t.Fatalf("expected sworn bond rescue, state=%s bondRescues=%d", coop.byUser["p2"].State, coop.byUser["p1"].BondRescues)
	}

	// Single-use coop_revive in coop_expedition (2nd attempt ignored)
	coop.mu.Lock()
	coop.byUser["p2"].State = "dead"
	coop.mu.Unlock()
	coop.ApplyCommand("p2", protocol.ClientCommand{Cmd: "coop_revive", Seq: 1})
	if coop.byUser["p2"].State != "alive" || !coop.byUser["p2"].CoopReviveUsed {
		t.Fatalf("expected first coop_revive to succeed in coop_expedition")
	}
	coop.mu.Lock()
	coop.byUser["p2"].State = "dead"
	coop.mu.Unlock()
	coop.ApplyCommand("p2", protocol.ClientCommand{Cmd: "coop_revive", Seq: 2})
	if coop.byUser["p2"].State != "dead" {
		t.Fatalf("expected second coop_revive in same match to be ignored")
	}

	// Firework cap at 5
	for i := 0; i < 8; i++ {
		coop.ApplyCommand("p1", protocol.ClientCommand{Cmd: "cast_firework", Seq: 10 + i})
	}
	if coop.FireworksCast != 5 {
		t.Fatalf("expected fireworks capped at 5, got %d", coop.FireworksCast)
	}

	// Chapter 2 boss check
	coop.mu.Lock()
	coop.minions = nil
	coop.mu.Unlock()
	coop.Step() // wave 2
	coop.mu.Lock()
	coop.minions = nil
	coop.mu.Unlock()
	coop.Step() // wave 3 boss
	if coop.boss.ID != "clockwork_kiln_lord" {
		t.Fatalf("expected ch2 boss clockwork_kiln_lord, got %+v", coop.boss)
	}
}

func TestWorkshopPuzzleClearBubbleLimitAndWallsSnapshot(t *testing.T) {
	eng := NewRoomEngine(protocol.CreateRoomReq{
		RoomID:            "r_puz_1",
		Mode:              "workshop_puzzle",
		PuzzleID:          "puz_test_1",
		PuzzleSpecRev:     1,
		IsAuthorVerify:    true,
		WorkshopTileTheme: "workshop_tile_wealth_temple",
		BubbleLimit:       2,
		CustomCrates:      []protocol.GridCoord{{X: 2, Y: 1}},
		CustomWalls:       []protocol.GridCoord{{X: 4, Y: 2}},
		Players:           []protocol.CreateRoomPlayer{{UserID: "u_author", HeroID: "guan_yu", TeamID: 1}},
	})
	snap := eng.Snapshot("snapshot")
	if len(snap.Players) != 1 || len(snap.Walls) == 0 || len(snap.Crates) != 1 || snap.BubblesRemaining != 2 {
		t.Fatalf("unexpected workshop snapshot: players=%d walls=%d crates=%d rem=%d",
			len(snap.Players), len(snap.Walls), len(snap.Crates), snap.BubblesRemaining)
	}
	// Place bubble at (1,1), move south to (1,3) out of blast range (power=2), wait for detonation to clear crate at (2,1).
	eng.ApplyCommand("u_author", protocol.ClientCommand{Cmd: "place_bubble", Seq: 1})
	eng.ApplyCommand("u_author", protocol.ClientCommand{Cmd: "move", Dir: "S", Seq: 2})
	finished := false
	for i := 0; i < 70; i++ {
		if eng.Step() {
			finished = true
			break
		}
	}
	if !finished {
		t.Fatalf("expected puzzle match to finish once all crates are cleared")
	}
	settle, ok := eng.BuildSettlementOnce()
	if !ok || settle.WinnerTeam != 1 || settle.PuzzleID != "puz_test_1" || !settle.IsAuthorVerify || !settle.Players[0].Won {
		t.Fatalf("unexpected workshop settlement: ok=%v payload=%+v", ok, settle)
	}
}

func TestSymmetricArenaCratesAndWeightedPickups(t *testing.T) {
	eng := NewRoomEngine(protocol.CreateRoomReq{
		RoomID: "r_sym_check",
		Mode:   "classic_pvp",
		Players: []protocol.CreateRoomPlayer{
			{UserID: "u1", HeroID: "guan_yu", TeamID: 1},
			{UserID: "u2", HeroID: "zhao_yun", TeamID: 2},
		},
	})
	for y := 0; y < GridH; y++ {
		for x := 0; x < GridW; x++ {
			if eng.grid[y][x] != eng.grid[GridH-1-y][GridW-1-x] {
				t.Fatalf("180-deg symmetry violation at (%d,%d)=%v vs (%d,%d)=%v",
					x, y, eng.grid[y][x], GridW-1-x, GridH-1-y, eng.grid[GridH-1-y][GridW-1-x])
			}
			if eng.grid[y][x] != eng.grid[y][GridW-1-x] {
				t.Fatalf("horizontal quadrant symmetry violation at (%d,%d) vs (%d,%d)",
					x, y, GridW-1-x, y)
			}
		}
	}

	// Verify weighted pickup distribution (needle kept ~12%, well below 22%) and MaxNeedles cap.
	counts := map[string]int{}
	eng.mu.Lock()
	eng.Affix = "treasure_drop"
	for i := 0; i < 600; i++ {
		before := len(eng.pickups)
		eng.maybeSpawnPickupLocked(1, 1)
		if len(eng.pickups) > before {
			pk := eng.pickups[len(eng.pickups)-1]
			counts[pk.Kind]++
		}
	}
	u1 := eng.byUser["u1"]
	u1.X, u1.Y = 1.5, 1.5
	for i := 0; i < 8; i++ {
		eng.pickups = append(eng.pickups, &pickupState{ID: 5000 + i, GridX: 1, GridY: 1, Kind: "needle"})
	}
	eng.mu.Unlock()
	eng.Step()
	if u1.Needles != MaxNeedles {
		t.Fatalf("expected Needles capped at %d, got %d", MaxNeedles, u1.Needles)
	}
	total := counts["capacity"] + counts["power"] + counts["speed"] + counts["needle"]
	if total == 0 || float64(counts["needle"])/float64(total) > 0.22 {
		t.Fatalf("expected needle drop rate <= 22%% (weighted ~12%%), got counts=%v", counts)
	}
}

func TestBilateralCornerSlideInputBufferAndFlameDedup(t *testing.T) {
	eng := NewRoomEngine(protocol.CreateRoomReq{
		RoomID: "r_feel_check",
		Mode:   "classic_pvp",
		Players: []protocol.CreateRoomPlayer{
			{UserID: "u1", HeroID: "guan_yu", TeamID: 1},
			{UserID: "u2", HeroID: "zhao_yun", TeamID: 2},
		},
	})

	// 1) Bilateral corner slide around pillar (2,2): player at (1.5, 2.08) moving East must slide up to lane y=1.5!
	eng.mu.Lock()
	u1 := eng.byUser["u1"]
	eng.grid[1][2] = tileEmpty
	u1.X, u1.Y = 1.5, 2.08
	eng.mu.Unlock()
	eng.ApplyCommand("u1", protocol.ClientCommand{Cmd: "move", Dir: "E", Seq: 1})
	for i := 0; i < 6; i++ {
		eng.Step()
	}
	if u1.Y >= 2.0 {
		t.Fatalf("expected bilateral corner slide up around pillar (2,2) into y<2.0, got x=%.2f y=%.2f", u1.X, u1.Y)
	}

	// 2) Input buffer: place_bubble pressed right before max-bubble frees up should fire within 0.15s buffer.
	eng.mu.Lock()
	u1.X, u1.Y = 1.5, 1.5
	u1.MoveDir = ""
	u1.MaxBubbles = 1
	eng.bubbles = []*bubbleState{{
		ID: 99, OwnerID: "u1", GridX: 5, GridY: 5, X: 5.5, Y: 5.5, Power: 1, FuseSec: 0.08,
	}}
	eng.mu.Unlock()
	eng.ApplyCommand("u1", protocol.ClientCommand{Cmd: "place_bubble", Seq: 2})
	// Advance 3 ticks (0.15s): bubble 99 bursts at tick 2, buffered command fires at (1,1)!
	for i := 0; i < 3; i++ {
		eng.Step()
	}
	if !eng.hasBubbleAt(1, 1) {
		t.Fatalf("expected buffered place_bubble at (1,1) to fire once slot freed")
	}

	// 3) Same-tick flame deduplication & trigger frame advancement once per tile.
	eng.mu.Lock()
	eng.flames = nil
	eng.bubbles = []*bubbleState{
		{ID: 101, OwnerID: "u1", GridX: 7, GridY: 3, Power: 2, FuseSec: 0.02},
		{ID: 102, OwnerID: "u2", GridX: 6, GridY: 3, Power: 2, FuseSec: 0.02},
	}
	eng.triggers[0].Frame = 0
	eng.mu.Unlock()
	eng.Step()
	overlap := 0
	for _, f := range eng.flames {
		if f.GridX == 7 && f.GridY == 3 {
			overlap++
		}
	}
	if overlap != 1 {
		t.Fatalf("expected overlapping flames on (7,3) deduplicated to 1 entry, got %d", overlap)
	}
	if eng.triggers[0].Frame != 1 {
		t.Fatalf("expected trigger (7,3) frame to advance exactly once per tick, got %d", eng.triggers[0].Frame)
	}
}
