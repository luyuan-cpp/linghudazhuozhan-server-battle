package sim

import (
	"testing"

	"github.com/luyuan-cpp/linghudazhuozhan-server-battle/internal/protocol"
)

func TestOfflineCoachAdaptsToHumanHabitsWithoutAlteringStats(t *testing.T) {
	eng := NewRoomEngine(protocol.CreateRoomReq{
		RoomID: "r_coach_adapt",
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
		}
	}
	if bot == nil {
		eng.mu.Unlock()
		t.Fatal("expected bot opponent")
	}
	baseSpd, basePow, baseBub := bot.Speed, bot.Power, bot.MaxBubbles
	bot.BotPersona = personaFarmer
	bot.BotAggression = 0.45
	// Simulate 14s elapsed with human hugging corners defensively ("edge_farmer").
	eng.ElapsedSec = 14.0
	eng.humanEdgeTicks = 50
	eng.humanCenterTicks = 5
	eng.humanBubblesPlaced = 1
	eng.maybeLocalHabitAdaptationLocked()
	aggAfter := bot.BotAggression
	style := eng.classifyHumanStyleLocked()
	eng.mu.Unlock()

	if style != "edge_farmer" {
		t.Fatalf("expected human style edge_farmer, got %q", style)
	}
	if aggAfter <= 0.45 {
		t.Fatalf("expected offline coach to increase bot aggression against edge_farmer, got %.2f", aggAfter)
	}
	if bot.Speed != baseSpd || bot.Power != basePow || bot.MaxBubbles != baseBub {
		t.Fatalf("0-P2W violation: offline coach must not modify stats")
	}
}

func TestOfflineCoachYieldsToRecentLLMDirective(t *testing.T) {
	eng := NewRoomEngine(protocol.CreateRoomReq{
		RoomID: "r_coach_yield",
		Mode:   "classic_pvp",
		Players: []protocol.CreateRoomPlayer{
			{UserID: "u1", HeroID: "zhao_yun", TeamID: 1},
		},
	})
	eng.ApplyTacticalDirective(TacticalDirective{
		Persona:    personaFarmer,
		Aggression: 0.30,
		FarmBias:   0.90,
		TrapBias:   0.70,
		RescueBias: 0.70,
	})

	eng.mu.Lock()
	var bot *playerState
	for _, p := range eng.players {
		if p.IsBot {
			bot = p
		}
	}
	eng.ElapsedSec = 14.0
	eng.lastLLMDirectiveAt = 10.0 // LLM directive arrived 4s ago -> coach must yield
	eng.humanCenterTicks = 60
	eng.humanEdgeTicks = 5
	eng.maybeLocalHabitAdaptationLocked()
	personaAfter := bot.BotPersona
	eng.mu.Unlock()

	if personaAfter != personaFarmer {
		t.Fatalf("expected offline coach to yield to recent LLM directive, persona changed to %q", personaAfter)
	}
}
