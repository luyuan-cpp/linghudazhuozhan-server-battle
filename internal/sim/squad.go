package sim

// Both contact and remote rescues award the same credit and bond event.
func (e *RoomEngine) rescueLocked(a, b *playerState) {
	b.State = "alive"
	b.TrappedSec = 0
	b.BotNeedleDelay = 0
	a.Rescues++
	e.pushEvent("rescued", a.UserID, b.UserID)
	if b.IsBot {
		e.emitBotEmoteLocked(b, "thanks")
	} else if a.IsBot {
		e.emitBotEmoteLocked(a, "cheer")
		e.emitBotCalloutLocked(a, "道友稳住，我来拉你一把！")
	}
	if (a.SwornPartnerID != "" && a.SwornPartnerID == b.UserID) || (b.SwornPartnerID != "" && b.SwornPartnerID == a.UserID) {
		a.BondRescues++
		e.pushEvent("bond_rescue", a.UserID, b.UserID)
	}
	if e.squad {
		b.BufferedCmd, b.BufferTTL = "", 0
		b.ShieldUntil = e.Tick + 10
		e.powers[a.TeamID].Charged = true
	}
}

const (
	comboCharge   = 8 * TickRateHz
	comboWindow   = 3 * TickRateHz
	comboDuration = 5 * TickRateHz / 2
)

type teamPower struct {
	Caller        string
	Deadline      int
	Charged, Used bool
}

func (e *RoomEngine) isSquadLocked() bool {
	if e.Mode != "classic_pvp" || len(e.players) != 4 || (e.humanCount != 4 && e.practice == nil) {
		return false
	}
	var counts [3]int
	for _, p := range e.players {
		counts[p.TeamID]++
	}
	return counts[1] == 2 && counts[2] == 2
}

func (e *RoomEngine) partnerLocked(p *playerState) *playerState {
	for _, a := range e.players {
		if a != p && a.TeamID == p.TeamID {
			return a
		}
	}
	return nil
}

func (e *RoomEngine) cancelCallLocked(p *playerState) {
	if e.squad {
		e.powers[p.TeamID].Caller = ""
	}
}

func (e *RoomEngine) powerStatusLocked(p *playerState) (ready, used bool, ticks int) {
	if !e.squad {
		return
	}
	s := &e.powers[p.TeamID]
	used = s.Used
	if used || e.Phase != "running" || (!s.Charged && e.Tick < comboCharge) || !p.Connected || p.State != "alive" {
		return
	}
	ally := e.partnerLocked(p)
	ready = ally != nil && ally.Connected && ally.State == "alive"
	if ready && s.Caller == p.UserID {
		ticks = max(0, s.Deadline-e.Tick)
	}
	return
}

func (e *RoomEngine) squadActionLocked(p *playerState, cmd string) bool {
	ally := e.partnerLocked(p)
	if ally == nil || !ally.Connected {
		return false
	}
	if cmd == "rescue" {
		if ally.State != "trapped" || p.Needles <= 0 {
			return false
		}
		p.Needles--
		e.rescueLocked(p, ally)
		return true
	}
	ready, _, _ := e.powerStatusLocked(p)
	if !ready {
		return false
	}
	s := &e.powers[p.TeamID]
	if s.Caller == "" || e.Tick >= s.Deadline {
		s.Caller, s.Deadline = p.UserID, e.Tick+comboWindow
		e.pushEvent("combo_call", p.UserID, ally.UserID)
		return true
	}
	if s.Caller != ally.UserID {
		return false
	}
	s.Caller, s.Used = "", true
	// Collect both crosses before breaking any crates, so overlapping
	// rays cannot pass through a crate removed earlier in this cast.
	var targets [8][2]int
	n := 0
	for _, hero := range []*playerState{p, ally} {
		hero.ShieldUntil = e.Tick + comboDuration
		for _, d := range [4][2]int{{0, -1}, {0, 1}, {-1, 0}, {1, 0}} {
			for r := 1; r <= 3; r++ {
				x, y := int(hero.X)+d[0]*r, int(hero.Y)+d[1]*r
				if !inBounds(x, y) || e.grid[y][x] == tileWall {
					break
				}
				if e.grid[y][x] == tileCrate {
					targets[n] = [2]int{x, y}
					n++
					break
				}
			}
		}
	}
	for _, v := range targets[:n] {
		x, y := v[0], v[1]
		if e.grid[y][x] == tileCrate {
			e.grid[y][x] = tileEmpty
			e.maybeSpawnPickupLocked(x, y)
		}
	}
	e.pushEvent("combo_cast", p.UserID, ally.UserID)
	return true
}
