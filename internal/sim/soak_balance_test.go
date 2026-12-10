package sim

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/luyuan-cpp/linghudazhuozhan-server-battle/internal/protocol"
)

func TestSnapshotDeltaOmitsStaticWallsAndShrinksPayload(t *testing.T) {
	eng := NewRoomEngine(protocol.CreateRoomReq{
		RoomID: "room_delta_bw",
		Mode:   "classic_pvp",
		Players: []protocol.CreateRoomPlayer{
			{UserID: "u1", HeroID: "guan_yu", TeamID: 1},
		},
	})
	fullRaw, err := json.Marshal(eng.Snapshot("snapshot"))
	if err != nil {
		t.Fatal(err)
	}
	slimSnap := eng.SnapshotWithOptions("snapshot", false)
	slimRaw, err := json.Marshal(slimSnap)
	if err != nil {
		t.Fatal(err)
	}
	if len(slimSnap.Walls) != 0 {
		t.Fatalf("expected 0 static walls on periodic snapshot, got %d", len(slimSnap.Walls))
	}
	if len(slimRaw) >= len(fullRaw)-800 {
		t.Fatalf("expected significant WS payload savings: full=%d slim=%d", len(fullRaw), len(slimRaw))
	}

	// Workshop puzzles keep custom walls even on periodic ticks.
	puzzle := NewRoomEngine(protocol.CreateRoomReq{
		RoomID: "room_puzzle_walls",
		Mode:   "workshop_puzzle",
		CustomWalls: []protocol.GridCoord{
			{X: 4, Y: 4},
		},
		Players: []protocol.CreateRoomPlayer{
			{UserID: "u1", HeroID: "guan_yu", TeamID: 1},
		},
	})
	if len(puzzle.SnapshotWithOptions("snapshot", false).Walls) == 0 {
		t.Fatalf("expected workshop_puzzle snapshots to retain custom walls")
	}
}

func TestMultiModeHeadlessSoakAndFairBalanceInvariants(t *testing.T) {
	scenarios := []struct {
		name    string
		mode    string
		affix   string
		chapter string
		ticks   int
	}{
		{name: "classic_standard", mode: "classic_pvp", affix: "standard", ticks: 600},
		{name: "classic_speed", mode: "classic_pvp", affix: "speed_festival", ticks: 400},
		{name: "bun_grab", mode: "bun_grab", affix: "chain_fire", ticks: 400},
		{name: "box_push", mode: "box_push", affix: "standard", ticks: 400},
		{name: "soccer_kick", mode: "soccer_kick", affix: "treasure_drop", ticks: 400},
		{name: "coop_ch1", mode: "coop_expedition", affix: "standard", chapter: "ch1_dragon_lantern", ticks: 500},
		{name: "coop_ch2", mode: "coop_expedition", affix: "chain_fire", chapter: "ch2_clockwork_kiln", ticks: 500},
		{name: "coop_ch3", mode: "coop_expedition", affix: "treasure_drop", chapter: "ch3_jade_bay_palace", ticks: 500},
	}

	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			eng := NewRoomEngine(protocol.CreateRoomReq{
				RoomID:            "soak_" + sc.name,
				Mode:              sc.mode,
				Affix:             sc.affix,
				ExpeditionChapter: sc.chapter,
				Players: []protocol.CreateRoomPlayer{
					{
						UserID:         "p_cosmetic",
						HeroID:         "guan_yu",
						BubbleSkinID:   "1445",
						OutfitID:       "outfit_guan_yu_vermilion",
						CompanionID:    "companion_jade_panda",
						CompanionStage: 2,
						MountSkinID:    "mount_golden_pumpkin_cart",
						DyeID:          "dye_vermilion_gold",
						TeamID:         1,
					},
					{
						UserID: "p_default",
						HeroID: "zhao_yun",
						TeamID: 2,
					},
				},
			})

			// Zero-P2W baseline: heavily skinned player and default player must start with identical combat stats.
			s0 := eng.Snapshot("snapshot")
			if len(s0.Players) < 2 {
				t.Fatalf("expected >= 2 players, got %d", len(s0.Players))
			}
			p0, p1 := s0.Players[0], s0.Players[1]
			if p0.Speed != p1.Speed || p0.MaxBubbles != p1.MaxBubbles || p0.Power != p1.Power || p0.Needles != p1.Needles {
				t.Fatalf("P2W stat drift detected: skinned=%+v default=%+v", p0, p1)
			}

			// Mark both humans disconnected or let bots run; also drive p_cosmetic periodically so arena sees active play.
			dirs := []string{"E", "S", "W", "N"}
			for tick := 0; tick < sc.ticks; tick++ {
				if tick%15 == 0 {
					eng.ApplyCommand("p_cosmetic", protocol.ClientCommand{Cmd: "move", Dir: dirs[(tick/15)%4], Seq: tick + 1})
				}
				if tick%40 == 5 {
					eng.ApplyCommand("p_cosmetic", protocol.ClientCommand{Cmd: "place_bubble", Seq: tick + 1000})
				}
				done := eng.Step()
				if tick%20 == 0 || done {
					snap := eng.SnapshotWithOptions("snapshot", false)
					if len(snap.Events) > 24 {
						t.Fatalf("unbounded event slice: %d", len(snap.Events))
					}
					for _, p := range snap.Players {
						if math.IsNaN(p.X) || math.IsNaN(p.Y) || p.X < 0 || p.X > GridW || p.Y < 0 || p.Y > GridH {
							t.Fatalf("invalid player pos at tick %d: %+v", tick, p)
						}
						if p.Needles < 0 || p.Needles > MaxNeedles {
							t.Fatalf("needle bound violation at tick %d: %d", tick, p.Needles)
						}
						if p.MaxBubbles < 1 || p.MaxBubbles > MaxBubbles || p.Power < 1 || p.Power > MaxPower {
							t.Fatalf("stat cap violation at tick %d: %+v", tick, p)
						}
						if p.Speed <= 0 || p.Speed > MaxSpeed*1.25 {
							t.Fatalf("speed cap violation at tick %d: %.2f", tick, p.Speed)
						}
					}
					for _, b := range snap.Bubbles {
						if math.IsNaN(b.X) || math.IsNaN(b.Y) || b.GridX < 0 || b.GridX >= GridW || b.GridY < 0 || b.GridY >= GridH {
							t.Fatalf("invalid bubble pos at tick %d: %+v", tick, b)
						}
					}
					for _, m := range snap.Minions {
						if math.IsNaN(m.X) || math.IsNaN(m.Y) || m.X < 0 || m.X > GridW || m.Y < 0 || m.Y > GridH {
							t.Fatalf("invalid minion pos at tick %d: %+v", tick, m)
						}
					}
					if snap.Boss.Active && (math.IsNaN(snap.Boss.X) || math.IsNaN(snap.Boss.Y) || snap.Boss.X < 0 || snap.Boss.X > GridW || snap.Boss.Y < 0 || snap.Boss.Y > GridH) {
						t.Fatalf("invalid boss pos at tick %d: %+v", tick, snap.Boss)
					}
				}
				if done {
					break
				}
			}
		})
	}
}
