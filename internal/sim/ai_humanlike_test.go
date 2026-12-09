package sim

import (
	"math"
	"testing"

	"github.com/luyuan-cpp/linghudazhuozhan-server-battle/internal/protocol"
)

func TestBlastFieldRespectsWallsAndChainDetonation(t *testing.T) {
	eng := NewRoomEngine(protocol.CreateRoomReq{
		RoomID: "r_blast_field",
		Mode:   "classic_pvp",
		Players: []protocol.CreateRoomPlayer{
			{UserID: "u1", HeroID: "guan_yu", TeamID: 1},
			{UserID: "u2", HeroID: "zhao_yun", TeamID: 2},
		},
	})
	eng.mu.Lock()
	// Clear row 1 from x=1..7, place a chain of two bubbles and verify wall at (2,2) blocks downward ray.
	for x := 1; x <= 7; x++ {
		eng.grid[1][x] = tileEmpty
	}
	eng.bubbles = []*bubbleState{
		{ID: 1, OwnerID: "u1", GridX: 1, GridY: 1, Power: 3, FuseSec: 0.5},
		{ID: 2, OwnerID: "u2", GridX: 3, GridY: 1, Power: 3, FuseSec: 2.4},
	}
	field := eng.computeBlastFieldLocked(nil)
	eng.mu.Unlock()

	// Bubble 2 at (3,1) is inside Bubble 1's blast ray -> its effective detonation time must chain down to 0.5s.
	if math.Abs(field[1][6]-0.5) > 0.01 {
		t.Fatalf("expected chained blast time 0.5 at (6,1), got %v", field[1][6])
	}
	// Tile (2,3) behind wall (2,2) must stay safe (+Inf).
	if !math.IsInf(field[3][2], 1) {
		t.Fatalf("expected wall at (2,2) to shield (2,3), got blast time %v", field[3][2])
	}
}

func TestBotAvoidsSuicidePlacementInDeadEnd(t *testing.T) {
	eng := NewRoomEngine(protocol.CreateRoomReq{
		RoomID: "r_deadend",
		Mode:   "classic_pvp",
		Players: []protocol.CreateRoomPlayer{
			{UserID: "u1", HeroID: "guan_yu", TeamID: 1},
		},
	})
	eng.mu.Lock()
	var bot *playerState
	for _, p := range eng.players {
		if p.IsBot {
			bot = p
			break
		}
	}
	if bot == nil {
		eng.mu.Unlock()
		t.Fatal("expected auto-spawned AI opponent")
	}
	// Surround (1,1) with crates at (2,1) and (1,2) so placing at (1,1) has zero escape tiles.
	eng.grid[1][2] = tileCrate
	eng.grid[2][1] = tileCrate
	bot.X, bot.Y = 1.5, 1.5
	canEscapeDeadEnd := eng.canEscapeIfPlaceBubbleLocked(bot, 1, 1)

	// Open an L-shaped escape corner (1,1)->(2,1)->(3,1)->(3,2) so placing at (1,1) is safe.
	eng.grid[1][2] = tileEmpty
	eng.grid[1][3] = tileEmpty
	eng.grid[2][3] = tileEmpty
	canEscapeOpen := eng.canEscapeIfPlaceBubbleLocked(bot, 1, 1)
	eng.mu.Unlock()

	if canEscapeDeadEnd {
		t.Fatalf("expected bot escape check to reject dead-end self-trap")
	}
	if !canEscapeOpen {
		t.Fatalf("expected bot escape check to allow safe L-corner placement")
	}
}

func TestBotHumanlikeDelayedNeedleAndSaveForTeammateRescue(t *testing.T) {
	eng := NewRoomEngine(protocol.CreateRoomReq{
		RoomID: "r_needle_human",
		Mode:   "coop_expedition",
		Players: []protocol.CreateRoomPlayer{
			{UserID: "human1", HeroID: "sun_wukong", TeamID: 1},
		},
	})
	eng.mu.Lock()
	var bot *playerState
	for _, p := range eng.players {
		if p.IsBot {
			bot = p
		}
	}
	if bot == nil {
		eng.mu.Unlock()
		t.Fatal("expected solo coop_expedition to spawn a partner AI")
	}
	// Place bot trapped with 1 needle and human far away -> MUST NOT instant-pop on tick 1!
	eng.minions = nil // keep arena clear for needle timing test
	bot.X, bot.Y = 1.5, 1.5
	bot.State = "trapped"
	bot.TrappedSec = TrappedTTL
	bot.Needles = 1
	eng.byUser["human1"].X, eng.byUser["human1"].Y = 13.5, 11.5
	eng.mu.Unlock()

	// After 1 tick (50ms), a human-like bot must still be trapped (no 0ms robotic needle!).
	eng.Step()
	if bot.State != "trapped" {
		t.Fatalf("bot popped needle instantaneously on tick 1; expected human reaction delay")
	}

	// Now bring human teammate close (within 2 tiles) -> bot should conserve its needle while teammate is near.
	eng.mu.Lock()
	eng.byUser["human1"].X, eng.byUser["human1"].Y = 2.6, 1.5
	eng.mu.Unlock()
	for i := 0; i < 30; i++ { // 1.5s elapsed
		eng.Step()
	}
	if bot.State != "trapped" || bot.Needles != 1 {
		t.Fatalf("expected bot to save needle when teammate is nearby, state=%s needles=%d", bot.State, bot.Needles)
	}

	// Move teammate away so bot must self-rescue before trapped timer runs out.
	eng.mu.Lock()
	eng.byUser["human1"].X, eng.byUser["human1"].Y = 13.5, 11.5
	eng.mu.Unlock()
	for i := 0; i < 15; i++ {
		eng.Step()
	}
	if bot.State != "alive" || bot.Needles != 0 {
		t.Fatalf("expected bot to eventually self-rescue with needle when alone, state=%s needles=%d", bot.State, bot.Needles)
	}
}

func TestCoopBossTelegraphSkillsTriggerStunAndOwnBubbleSafety(t *testing.T) {
	eng := NewRoomEngine(protocol.CreateRoomReq{
		RoomID:            "r_boss_tactics",
		Mode:              "coop_expedition",
		ExpeditionChapter: "ch3_jade_bay_palace",
		Players: []protocol.CreateRoomPlayer{
			{UserID: "u1", HeroID: "guan_yu", TeamID: 1},
		},
	})
	// Advance directly to Wave 3 boss active state.
	eng.mu.Lock()
	eng.Wave = 2
	eng.minions = nil
	eng.mu.Unlock()
	eng.Step() // spawns wave 3 boss in arrival phase
	for i := 0; i < 25; i++ {
		eng.Step() // finish 1.0s arrival phase -> active
	}

	// Let boss telegraph & execute a chapter-3 skill (sliding tide bubble).
	eng.mu.Lock()
	eng.boss.AttackCD = 0.05
	initialHP := eng.boss.HP
	eng.mu.Unlock()

	sawTelegraph := false
	sawSkill := false
	for i := 0; i < 40; i++ {
		eng.Step()
		snap := eng.Snapshot("snapshot")
		for _, ev := range snap.Events {
			if ev.Kind == "boss_telegraph" {
				sawTelegraph = true
			}
			if ev.Kind == "boss_skill" {
				sawSkill = true
			}
		}
		if sawTelegraph && sawSkill {
			break
		}
	}
	if !sawTelegraph || !sawSkill {
		t.Fatalf("expected boss_telegraph and boss_skill events, got telegraph=%v skill=%v", sawTelegraph, sawSkill)
	}

	// Verify boss's own flame never hurts boss itself.
	eng.mu.Lock()
	bx, by := int(math.Floor(eng.boss.X)), int(math.Floor(eng.boss.Y))
	eng.addFlameLocked(bx, by, "boss")
	eng.mu.Unlock()
	eng.Step()
	if eng.boss.HP != initialHP {
		t.Fatalf("boss must not take damage from its own flames: hp=%d initial=%d", eng.boss.HP, initialHP)
	}

	// Verify activating a map trigger stuns the active boss into bump phase.
	eng.mu.Lock()
	eng.boss.Phase = "active"
	eng.boss.StunImmunitySec = 0
	tr := eng.triggers[0]
	u1 := eng.byUser["u1"]
	u1.X, u1.Y = float64(tr.GridX)+0.5, float64(tr.GridY)+0.5
	u1.State = "alive"
	eng.mu.Unlock()
	eng.ApplyCommand("u1", protocol.ClientCommand{Cmd: "trigger_switch", Seq: 1})
	if eng.boss.Phase != "bump" {
		t.Fatalf("expected map trigger to stagger boss into bump phase, got %s", eng.boss.Phase)
	}
}

func TestTacticalDirectiveStrictZeroP2WAndBounds(t *testing.T) {
	eng := NewRoomEngine(protocol.CreateRoomReq{
		RoomID: "r_llm_zero_p2w",
		Mode:   "classic_pvp",
		Players: []protocol.CreateRoomPlayer{
			{UserID: "u1", HeroID: "guan_yu", TeamID: 1},
		},
	})
	snapBefore := eng.Snapshot("snapshot")
	var botBefore protocol.PlayerSnapshot
	for _, p := range snapBefore.Players {
		if p.IsBot {
			botBefore = p
		}
	}

	applied := eng.ApplyTacticalDirective(TacticalDirective{
		Persona:    "trickster",
		Aggression: 999.0, // out-of-range must clamp cleanly
		FarmBias:   -5.0,
		TrapBias:   0.92,
		RescueBias: 0.85,
		Emote:      "smirk",
		Callout:    "看我卡拐角封你退路！",
	})
	if !applied {
		t.Fatalf("expected tactical directive to apply to active bot")
	}

	snapAfter := eng.Snapshot("snapshot")
	for _, p := range snapAfter.Players {
		if p.IsBot {
			if p.Speed != botBefore.Speed || p.Power != botBefore.Power || p.MaxBubbles != botBefore.MaxBubbles || p.Needles != botBefore.Needles {
				t.Fatalf("0-P2W violation: tactical directive altered combat stats: before=%+v after=%+v", botBefore, p)
			}
		}
	}
	sawCallout := false
	for _, ev := range snapAfter.Events {
		if ev.Kind == "ai_callout" {
			sawCallout = true
		}
	}
	if !sawCallout {
		t.Fatalf("expected ai_callout event after applying directive")
	}
}
