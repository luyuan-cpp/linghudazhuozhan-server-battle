package sim

import (
	"testing"

	"github.com/luyuan-cpp/linghudazhuozhan-server-battle/internal/protocol"
)

func TestWorkshopPuzzleCustomLayoutBubbleLimitAndAuthorVerifySettlement(t *testing.T) {
	eng := NewRoomEngine(protocol.CreateRoomReq{
		RoomID:            "r_workshop_verify",
		Mode:              "workshop_puzzle",
		PuzzleID:          "puz_author_1",
		PuzzleSpecRev:     2,
		IsAuthorVerify:    true,
		WorkshopTileTheme: "workshop_tile_wealth_temple",
		BubbleLimit:       2,
		CustomWalls:       []protocol.GridCoord{{X: 4, Y: 2}},
		CustomCrates:      []protocol.GridCoord{{X: 2, Y: 1}},
		Players: []protocol.CreateRoomPlayer{
			{UserID: "author_1", HeroID: "guan_yu", TeamID: 1},
		},
	})
	snap := eng.Snapshot("snapshot")
	if snap.PuzzleID != "puz_author_1" || snap.WorkshopTileTheme != "workshop_tile_wealth_temple" || snap.BubblesRemaining != 2 {
		t.Fatalf("unexpected workshop snapshot header: %+v", snap)
	}
	if len(snap.Crates) != 1 || snap.Crates[0].GridX != 2 || snap.Crates[0].GridY != 1 {
		t.Fatalf("expected 1 custom crate at (2,1), got %+v", snap.Crates)
	}

	// Place bubble at (1,1) and move south away from blast to destroy crate at (2,1).
	eng.ApplyCommand("author_1", protocol.ClientCommand{Cmd: "place_bubble", Seq: 1})
	eng.ApplyCommand("author_1", protocol.ClientCommand{Cmd: "move", Dir: "S", Seq: 2})
	finished := false
	for i := 0; i < 65; i++ {
		if i == 15 {
			eng.ApplyCommand("author_1", protocol.ClientCommand{Cmd: "move", Dir: "E", Seq: 3})
		}
		if eng.Step() {
			finished = true
			break
		}
	}
	if !finished {
		t.Fatalf("expected workshop_puzzle to finish once sole crate is destroyed")
	}
	settle, ok := eng.BuildSettlementOnce()
	if !ok || settle.WinnerTeam != 1 || settle.PuzzleID != "puz_author_1" || settle.PuzzleSpecRev != 2 || !settle.IsAuthorVerify {
		t.Fatalf("unexpected workshop settlement: ok=%v payload=%+v", ok, settle)
	}
}

func TestBotDifficultyProfilesAndCalloutCooldown(t *testing.T) {
	casual := NewRoomEngine(protocol.CreateRoomReq{
		RoomID:        "r_diff_casual",
		Mode:          "classic_pvp",
		BotDifficulty: "casual",
		Players:       []protocol.CreateRoomPlayer{{UserID: "u1", HeroID: "guan_yu", TeamID: 1}},
	})
	master := NewRoomEngine(protocol.CreateRoomReq{
		RoomID:        "r_diff_master",
		Mode:          "classic_pvp",
		BotDifficulty: "master",
		Players:       []protocol.CreateRoomPlayer{{UserID: "u1", HeroID: "guan_yu", TeamID: 1}},
	})
	cp := casual.botProfileLocked()
	mp := master.botProfileLocked()
	if !(cp.reactMin > mp.reactMin && cp.chainDepth >= 0 && mp.chainDepth < 0) {
		t.Fatalf("expected casual slower/bounded vs master faster/full-chain: casual=%+v master=%+v", cp, mp)
	}

	// Verify bot callout helper emits event and respects cooldown.
	casual.mu.Lock()
	var bot *playerState
	for _, p := range casual.players {
		if p.IsBot {
			bot = p
			break
		}
	}
	casual.emitBotCalloutLocked(bot, "道友稳住，我来拉你一把！")
	firstCount := len(casual.events)
	casual.emitBotCalloutLocked(bot, "重复喊话应被冷却拦截")
	secondCount := len(casual.events)
	casual.mu.Unlock()
	if firstCount == 0 || secondCount != firstCount {
		t.Fatalf("expected callout emit once with cooldown guard, got before=%d after=%d", firstCount, secondCount)
	}
}
