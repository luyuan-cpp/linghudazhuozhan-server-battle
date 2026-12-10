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

func TestBotChainHorizonScalesByDifficulty(t *testing.T) {
	// 3-bomb chain along row 1: b1(1,1,0.5s) -> b2(3,1,2.4s) -> b3(5,1,2.4s).
	// Casual (1 hop) propagates b1->b2 only, leaving b3's outer tile (7,1) at 2.4s so human multi-chain traps work!
	// Master (-1 full hops) propagates all the way down to 0.5s at (7,1).
	setup := func(diff string) [GridH][GridW]float64 {
		eng := NewRoomEngine(protocol.CreateRoomReq{
			RoomID:        "r_chain_" + diff,
			Mode:          "classic_pvp",
			BotDifficulty: diff,
			Players:       []protocol.CreateRoomPlayer{{UserID: "u1", HeroID: "guan_yu", TeamID: 1}},
		})
		eng.mu.Lock()
		defer eng.mu.Unlock()
		for x := 1; x <= 9; x++ {
			eng.grid[1][x] = tileEmpty
		}
		eng.bubbles = []*bubbleState{
			{ID: 1, OwnerID: "u1", GridX: 1, GridY: 1, Power: 2, FuseSec: 0.5},
			{ID: 2, OwnerID: "u1", GridX: 3, GridY: 1, Power: 2, FuseSec: 2.4},
			{ID: 3, OwnerID: "u1", GridX: 5, GridY: 1, Power: 2, FuseSec: 2.4},
		}
		prof := eng.botProfileLocked()
		return eng.computeBlastFieldDepthLocked(nil, prof.chainDepth)
	}

	casualField := setup("casual")
	masterField := setup("master")
	if math.Abs(casualField[1][7]-2.4) > 0.05 {
		t.Fatalf("expected casual 1-hop horizon to leave 3rd-chain tile (7,1) at 2.4s, got %v", casualField[1][7])
	}
	if math.Abs(masterField[1][7]-0.5) > 0.05 {
		t.Fatalf("expected master full-chain horizon to foresee 0.5s blast at (7,1), got %v", masterField[1][7])
	}
}

func TestBotEscapeAfterPlaceBubbleChoosesSafeLane(t *testing.T) {
	eng := NewRoomEngine(protocol.CreateRoomReq{
		RoomID:        "r_safe_retreat",
		Mode:          "classic_pvp",
		BotDifficulty: "normal",
		Players:       []protocol.CreateRoomPlayer{{UserID: "u1", HeroID: "guan_yu", TeamID: 1}},
	})
	eng.mu.Lock()
	var bot *playerState
	for _, p := range eng.players {
		if p.IsBot {
			bot = p
			break
		}
	}
	// Clear row 1 & col 3 around (3,1); seal west (2,1) & east dead-end (4,1) with crates at (5,1),
	// leaving south L-corner (3,2)->(3,3) as the ONLY safe escape lane from a bubble at (3,1).
	for y := 1; y <= 4; y++ {
		for x := 1; x <= 6; x++ {
			if eng.grid[y][x] != tileWall {
				eng.grid[y][x] = tileEmpty
			}
		}
	}
	eng.grid[1][2] = tileCrate
	eng.grid[1][5] = tileCrate // (4,1) is a dead end inside power=2 blast line!
	eng.grid[2][3] = tileEmpty
	eng.grid[3][3] = tileEmpty
	eng.grid[3][4] = tileEmpty
	bot.X, bot.Y = 3.5, 1.5
	bot.Power = 2
	eng.placeBubbleLocked(bot)
	field := eng.computeBlastFieldLocked(nil)
	bfs := eng.bfsReachableLocked(bot, 3, 1, &field, -1, -1, 0.22)
	escDir := eng.chooseBestEscapeDirLocked(bot, 3, 1, &field, &bfs)
	eng.mu.Unlock()

	if escDir != "S" {
		t.Fatalf("expected bot to retreat S into safe L-corner instead of E dead-end, got %q", escDir)
	}
}

func TestBotKickSafetyAndBunGrabEscort(t *testing.T) {
	eng := NewRoomEngine(protocol.CreateRoomReq{
		RoomID: "r_kick_escort",
		Mode:   "bun_grab",
		Players: []protocol.CreateRoomPlayer{
			{UserID: "u1", HeroID: "guan_yu", TeamID: 1},
			{UserID: "u2", HeroID: "zhao_yun", TeamID: 2},
		},
	})
	eng.mu.Lock()
	for x := 1; x <= 6; x++ {
		eng.grid[1][x] = tileEmpty
	}
	eng.grid[1][7] = tileCrate // Bubble kicked east from (2,1) stops cleanly at (6,1).
	// Spawn an allied bot on team 1 next to a bubble aimed east where an ally u1 stands at (5,1).
	bot := &playerState{
		UserID: "bot_t1", Nickname: "青松道友", HeroID: "lin_chong", TeamID: 1,
		IsBot: true, Connected: true, X: 1.5, Y: 1.5, Facing: "E", State: "alive",
		Speed: BaseSpeed, MaxBubbles: BaseBubbles, Power: 2, Needles: 1,
	}
	eng.initBotPersona(bot, personaPartner)
	eng.players = append(eng.players, bot)
	eng.byUser[bot.UserID] = bot

	eng.byUser["u1"].X, eng.byUser["u1"].Y = 5.5, 1.5
	eng.byUser["u2"].X, eng.byUser["u2"].Y = 6.5, 1.5
	bub := &bubbleState{ID: 99, OwnerID: "u2", GridX: 2, GridY: 1, X: 2.5, Y: 1.5, Power: 2, FuseSec: 1.2, PassUsers: map[string]bool{}}
	eng.bubbles = []*bubbleState{bub}
	safeWhenAllyInBlast := eng.kickIsSafeForAlliesLocked(bot, bub, 1, 0)

	// Move ally safely out of the blast lane -> kick becomes safe.
	eng.byUser["u1"].X, eng.byUser["u1"].Y = 1.5, 5.5
	safeWhenAllyClear := eng.kickIsSafeForAlliesLocked(bot, bub, 1, 0)

	// Also verify bun_grab escort_bun intent activates when allied teammate carries the bun.
	eng.bubbles = nil
	eng.buns[0].HolderID = "u1"
	eng.byUser["u1"].CarryingBun = true
	eng.byUser["u1"].X, eng.byUser["u1"].Y = 3.5, 1.5
	eng.byUser["u2"].X, eng.byUser["u2"].Y = 13.5, 11.5
	eng.ElapsedSec = 5.0
	bot.BotCooldown = 0
	field := eng.computeBlastFieldLocked(nil)
	eng.decideBotActionLocked(bot, 1, 1, &field, eng.botProfileLocked())
	escortIntent := bot.BotIntent
	eng.mu.Unlock()

	if safeWhenAllyInBlast {
		t.Fatalf("expected bot kick safety check to block kicking a bubble into an ally's blast lane")
	}
	if !safeWhenAllyClear {
		t.Fatalf("expected bot kick safety check to allow kick once ally is clear")
	}
	if escortIntent != "escort_bun" {
		t.Fatalf("expected allied bot to enter escort_bun intent when teammate carries bun, got %q", escortIntent)
	}
}

func TestBotFullMatchSimulationHumanlikePlay(t *testing.T) {
	// Simulate 35 seconds (700 ticks @ 20Hz) of solo classic_pvp + solo coop_expedition.
	// Verifies bots navigate actively without corner-stuck loops, farm crates/place safe bubbles,
	// keep identical 0-P2W base stats, and never spam instant robotic resets.
	for _, mode := range []string{"classic_pvp", "coop_expedition"} {
		eng := NewRoomEngine(protocol.CreateRoomReq{
			RoomID:        "r_sim_" + mode,
			Mode:          mode,
			BotDifficulty: "normal",
			Players:       []protocol.CreateRoomPlayer{{UserID: "u1", HeroID: "sun_wukong", TeamID: 1}},
		})
		var startX, startY float64
		var botID string
		initSnap := eng.Snapshot("snapshot")
		for _, p := range initSnap.Players {
			if p.IsBot {
				botID = p.UserID
				startX, startY = p.X, p.Y
				if p.Speed != BaseSpeed || p.Power != BasePower || p.MaxBubbles != BaseBubbles {
					t.Fatalf("%s 0-P2W violation on bot spawn: %+v", mode, p)
				}
			}
		}
		if botID == "" {
			t.Fatalf("%s expected auto-spawned bot", mode)
		}

		maxDisplacement := 0.0
		botPlacedBubble := false
		for tick := 0; tick < 700; tick++ {
			if eng.Step() {
				break
			}
			if tick%10 == 0 {
				s := eng.Snapshot("snapshot")
				for _, p := range s.Players {
					if p.UserID == botID {
						d := math.Hypot(p.X-startX, p.Y-startY)
						if d > maxDisplacement {
							maxDisplacement = d
						}
					}
				}
				for _, ev := range s.Events {
					if ev.Kind == "bubble_place" && ev.ActorID == botID {
						botPlacedBubble = true
					}
				}
			}
		}
		if maxDisplacement < 2.0 {
			t.Fatalf("%s bot appeared stuck near spawn (maxDisplacement=%.2f)", mode, maxDisplacement)
		}
		if !botPlacedBubble {
			t.Fatalf("%s bot never placed a tactical bubble over 35s simulation", mode)
		}
	}
}
