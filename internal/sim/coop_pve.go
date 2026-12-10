package sim

import (
	"fmt"
	"math"
)

// Coop expedition PVE intelligence:
// - Minions split into chaser / flanker / harasser roles and dodge imminent explosions.
// - Chapter bosses telegraph skills, adapt when enraged (<50% HP), and interact with the 4 map triggers.

const (
	minionRoleChaser   = "chaser"
	minionRoleFlanker  = "flanker"
	minionRoleHarasser = "harasser"
)

func (e *RoomEngine) stepCoopLocked() {
	if e.Mode != "coop_expedition" {
		return
	}
	field := e.computeBlastFieldLocked(nil)

	e.stepCoopMinionsLocked(&field)

	if e.Wave < 3 && len(e.minions) == 0 {
		e.spawnCoopWave(e.Wave + 1)
		return
	}
	if e.boss.Active {
		e.stepCoopBossLocked(&field)
	}
}

func (e *RoomEngine) stepCoopMinionsLocked(field *[GridH][GridW]float64) {
	dirs := [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}

	for _, m := range e.minions {
		if m.HurtCooldownSec > 0 {
			m.HurtCooldownSec -= TickDt
		}
		m.ThinkCD -= TickDt
		if m.ThinkCD <= 0 {
			m.ThinkCD = 0.25 + e.randFloat()*0.20
			e.chooseMinionDirLocked(m, field, dirs)
		}

		spd := 1.95
		if m.Role == minionRoleFlanker {
			spd = 2.15
		}
		nx := m.X + m.DirX*spd*TickDt
		ny := m.Y + m.DirY*spd*TickDt
		// Gently pull minion toward lane center on perpendicular axis so it turns corners smoothly.
		if m.DirX != 0 {
			ny = moveToward(m.Y, math.Floor(m.Y)+0.5, spd*0.65*TickDt)
		} else if m.DirY != 0 {
			nx = moveToward(m.X, math.Floor(m.X)+0.5, spd*0.65*TickDt)
		}
		gx, gy := int(math.Floor(nx)), int(math.Floor(ny))

		blocked := !inBounds(gx, gy) || e.grid[gy][gx] != tileEmpty || e.hasBubbleAt(gx, gy)
		dangerAhead := inBounds(gx, gy) && field[gy][gx] <= 0.75
		if blocked || (dangerAhead && e.randFloat() < 0.80) {
			// Pick best alternate direction instead of dumb 1D ping-pong.
			e.chooseMinionDirLocked(m, field, dirs)
		} else {
			m.X = nx
			m.Y = ny
		}

		// Contact traps alive players.
		for _, p := range e.players {
			if p.State == "alive" && math.Hypot(p.X-m.X, p.Y-m.Y) <= 0.65 {
				p.State = "trapped"
				p.TrappedSec = TrappedTTL
				p.MoveDir = ""
				if !p.IsBot {
					e.humanTrappedCount++
				}
				e.pushEvent("minion_trap", m.Kind, p.UserID)
			}
		}
	}
}

func (e *RoomEngine) chooseMinionDirLocked(m *minionState, field *[GridH][GridW]float64, dirs [4][2]int) {
	mx, my := int(math.Floor(m.X)), int(math.Floor(m.Y))
	tx, ty := e.pickMinionTargetTileLocked(m)

	bestScore := -1e9
	bestDX, bestDY := m.DirX, m.DirY
	for _, d := range dirs {
		nx, ny := mx+d[0], my+d[1]
		if !inBounds(nx, ny) || e.grid[ny][nx] != tileEmpty || e.hasBubbleAt(nx, ny) {
			continue
		}
		sc := -math.Hypot(float64(tx-nx), float64(ty-ny)) * 3.0
		// Dodge imminent explosions like an aware adversary (leaving slight vulnerability window).
		if field[ny][nx] <= 0.90 {
			sc -= 35.0
		} else if !math.IsInf(field[ny][nx], 1) {
			sc -= 6.0
		}
		// Keep momentum mildly to avoid jitter.
		if float64(d[0]) == m.DirX && float64(d[1]) == m.DirY {
			sc += 1.2
		}
		sc += e.randFloat() * 0.8
		if sc > bestScore {
			bestScore = sc
			bestDX, bestDY = float64(d[0]), float64(d[1])
		}
	}
	m.DirX = bestDX
	m.DirY = bestDY
}

func (e *RoomEngine) pickMinionTargetTileLocked(m *minionState) (int, int) {
	// Harasser pressures trapped players to contest rescue, or contests nearest pickup.
	if m.Role == minionRoleHarasser {
		for _, p := range e.players {
			if p.State == "trapped" {
				return int(math.Floor(p.X)), int(math.Floor(p.Y))
			}
		}
	}

	var target *playerState
	bestDist := 1e9
	for _, p := range e.players {
		if p.State != "alive" {
			continue
		}
		d := math.Hypot(p.X-m.X, p.Y-m.Y)
		if !p.IsBot {
			d -= 1.0 // Mild preference to pressure human players directly.
		}
		if d < bestDist {
			bestDist = d
			target = p
		}
	}
	if target == nil {
		return GridW / 2, GridH / 2
	}
	if m.Role == minionRoleFlanker {
		// Aim 2 tiles ahead of target's movement direction to cut off escape lanes.
		return e.predictTile(target, 2)
	}
	return int(math.Floor(target.X)), int(math.Floor(target.Y))
}

func (e *RoomEngine) stepCoopBossLocked(field *[GridH][GridW]float64) {
	if e.boss.StunImmunitySec > 0 {
		e.boss.StunImmunitySec -= TickDt
	}
	if e.boss.HurtCooldownSec > 0 {
		e.boss.HurtCooldownSec -= TickDt
	}
	switch e.boss.Phase {
	case "arrival", "bump":
		e.boss.PhaseSec -= TickDt
		if e.boss.PhaseSec <= 0 {
			e.boss.Phase = "active"
		}
	case "defeat":
		e.boss.PhaseSec -= TickDt
		if e.boss.PhaseSec <= 0 {
			e.boss.Active = false
			e.Phase = "finished"
			e.WinnerTeam = 1
			e.pushEvent("coop_victory", "team1", "合作探险通关")
		}
	case "active":
		// Enrage threshold at <= 50% HP.
		if !e.boss.Enraged && e.boss.MaxHP > 0 && e.boss.HP*2 <= e.boss.MaxHP {
			e.boss.Enraged = true
			e.pushEvent("boss_enrage", "boss", fmt.Sprintf("%s进入二阶段狂暴", e.boss.Name))
		}

		// Handle telegraphed skill wind-up before casting so players can read & counterplay.
		if e.boss.TelegraphSec > 0 {
			e.boss.TelegraphSec -= TickDt
			if e.boss.TelegraphSec <= 0 {
				e.executeBossSkillLocked()
			}
			return
		}

		// Brief post-skill recovery window so players get a clean counterattack opening.
		if e.boss.PostSkillPause > 0 {
			e.boss.PostSkillPause -= TickDt
			return
		}

		// Adaptive movement: dodge player bomb lines when enraged or pressured instead of blindly patrolling.
		e.moveBossTacticallyLocked(field)

		// Skill cooldown & telegraph start.
		e.boss.AttackCD -= TickDt
		if e.boss.AttackCD <= 0 {
			e.beginBossTelegraphLocked()
		}
	}
}

func (e *RoomEngine) moveBossTacticallyLocked(field *[GridH][GridW]float64) {
	bx, by := int(math.Floor(e.boss.X)), int(math.Floor(e.boss.Y))
	speed := 2.0
	if e.boss.Enraged {
		speed = 2.65
	}
	if e.boss.Tactic == "flank_pressure" {
		speed += 0.25
	}

	// If boss is standing in an imminent player blast line, actively evade!
	if inBounds(bx, by) && field[by][bx] <= 1.25 {
		bestX, bestY := e.boss.X, e.boss.Y
		bestSafe := field[by][bx]
		for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
			nx, ny := bx+d[0], by+d[1]
			if nx < 2 || nx > GridW-3 || ny < 2 || ny > GridH-3 || e.grid[ny][nx] == tileWall {
				continue
			}
			if field[ny][nx] > bestSafe {
				bestSafe = field[ny][nx]
				bestX = float64(nx) + 0.5
				bestY = float64(ny) + 0.5
			}
		}
		e.boss.X = moveToward(e.boss.X, bestX, speed*TickDt)
		e.boss.Y = moveToward(e.boss.Y, bestY, speed*TickDt)
		return
	}

	// Patrol horizontally with gentle vertical tracking toward nearest alive player.
	nx := e.boss.X + e.boss.PatrolDir*speed*TickDt
	if nx < 2.5 || nx > float64(GridW)-2.5 {
		e.boss.PatrolDir = -e.boss.PatrolDir
	} else {
		e.boss.X = nx
	}

	target := e.nearestAlivePlayerLocked(e.boss.X, e.boss.Y)
	if target != nil {
		// Chapter 3 and flank_pressure boss tracks vertical band more actively.
		trackY := float64(GridH/2) + 0.5
		if e.boss.ID == "jade_bay_sovereign" || e.boss.Enraged || e.boss.Tactic == "flank_pressure" {
			trackY = math.Max(2.5, math.Min(float64(GridH)-2.5, target.Y))
		}
		e.boss.Y = moveToward(e.boss.Y, trackY, speed*0.45*TickDt)
	}
}

func (e *RoomEngine) beginBossTelegraphLocked() {
	target := e.nearestAlivePlayerLocked(e.boss.X, e.boss.Y)
	tx, ty := GridW/2, GridH/2
	if target != nil {
		tx, ty = e.predictTile(target, 1)
	}
	e.boss.SkillTargetX = tx
	e.boss.SkillTargetY = ty
	e.boss.SkillIndex++

	skill := "lantern_lead_bombs"
	switch e.boss.ID {
	case "clockwork_kiln_lord":
		if e.boss.Enraged && len(e.minions) < 2 && e.boss.SkillIndex%2 == 0 {
			skill = "kiln_summon"
		} else {
			skill = "kiln_grid_seal"
		}
	case "jade_bay_sovereign":
		if e.boss.SkillIndex%2 == 1 {
			skill = "tide_slide_shot"
		} else {
			skill = "lantern_lead_bombs"
		}
	default: // dragon_lantern_beast
		if e.boss.Tactic == "zone_control" || e.boss.SkillIndex%2 == 0 {
			skill = "lantern_cross"
		} else {
			skill = "lantern_lead_bombs"
		}
	}

	e.boss.PendingSkill = skill
	e.boss.TelegraphSec = 0.85
	if e.boss.Enraged {
		e.boss.TelegraphSec = 0.65
	}
	e.pushEvent("boss_telegraph", "boss", fmt.Sprintf("%s@%d,%d", skill, tx, ty))
}

func (e *RoomEngine) executeBossSkillLocked() {
	skill := e.boss.PendingSkill
	e.boss.PendingSkill = ""
	if e.boss.Enraged {
		e.boss.AttackCD = 2.6
		e.boss.PostSkillPause = 0.25
	} else {
		e.boss.AttackCD = 3.4
		e.boss.PostSkillPause = 0.40
	}

	bx, by := int(math.Floor(e.boss.X)), int(math.Floor(e.boss.Y))
	switch skill {
	case "lantern_lead_bombs":
		// Drop 2 predictive lantern bubbles ahead of player's path.
		e.spawnBossBubbleLocked(e.boss.SkillTargetX, e.boss.SkillTargetY, 2, 2.2, "")
		e.spawnBossBubbleLocked(bx, by, 2, 2.2, "")
	case "lantern_cross", "kiln_grid_seal":
		// Symmetric cross zone denial around boss (leaves safe cover behind walls).
		for _, off := range [4][2]int{{2, 0}, {-2, 0}, {0, 2}, {0, -2}} {
			e.spawnBossBubbleLocked(bx+off[0], by+off[1], 2, 2.3, "")
		}
	case "kiln_summon":
		if len(e.minions) < 2 {
			sx, sy := bx, by
			if !inBounds(sx, sy) || e.grid[sy][sx] != tileEmpty {
				sx, sy = GridW/2, GridH/2
			}
			e.minions = append(e.minions, &minionState{
				ID:               e.allocID(),
				Kind:             "dew_jade_slime",
				Role:             minionRoleFlanker,
				HasSecondaryCoat: true,
				X:                float64(sx) + 0.5,
				Y:                float64(sy) + 0.5,
				HP:               1,
				DirX:             1,
			})
		}
	case "tide_slide_shot":
		// Launch a sliding wave bubble toward nearest alive player!
		target := e.nearestAlivePlayerLocked(e.boss.X, e.boss.Y)
		slideDir := "E"
		if target != nil {
			dx := target.X - e.boss.X
			dy := target.Y - e.boss.Y
			if math.Abs(dx) >= math.Abs(dy) {
				if dx < 0 {
					slideDir = "W"
				} else {
					slideDir = "E"
				}
			} else {
				if dy < 0 {
					slideDir = "N"
				} else {
					slideDir = "S"
				}
			}
		}
		ddx, ddy := dirDelta(slideDir)
		e.spawnBossBubbleLocked(bx+ddx, by+ddy, 2, 2.0, slideDir)
	}
	e.pushEvent("boss_skill", "boss", skill)
}

func (e *RoomEngine) spawnBossBubbleLocked(gx, gy, power int, fuse float64, slideDir string) {
	if !inBounds(gx, gy) || e.grid[gy][gx] != tileEmpty || e.hasBubbleAt(gx, gy) {
		return
	}
	e.bubbles = append(e.bubbles, &bubbleState{
		ID:         e.allocID(),
		OwnerID:    "boss",
		SkinID:     "1445",
		GridX:      gx,
		GridY:      gy,
		X:          float64(gx) + 0.5,
		Y:          float64(gy) + 0.5,
		Power:      power,
		FuseSec:    fuse,
		SlidingDir: slideDir,
		PassUsers:  make(map[string]bool),
	})
}

// onTriggerActivatedForBossLocked rewards players / AI partners who activate map triggers
// during a Boss fight by interrupting telegraphs and briefly staggering the boss.
func (e *RoomEngine) onTriggerActivatedForBossLocked(actorID string, elementID int) {
	if e.Mode != "coop_expedition" || !e.boss.Active || e.boss.Phase != "active" || e.boss.StunImmunitySec > 0 {
		return
	}
	e.boss.TelegraphSec = 0
	e.boss.PendingSkill = ""
	e.boss.Phase = "bump"
	e.boss.PhaseSec = 0.95
	e.boss.StunImmunitySec = 6.0
	e.pushEvent("boss_trigger_stun", actorID, fmt.Sprintf("element=%d", elementID))
	if actor, ok := e.byUser[actorID]; ok && actor.IsBot {
		e.emitBotCalloutLocked(actor, "机关破招成功，快趁僵直齐炸首领！")
	}
}

func (e *RoomEngine) nearestAlivePlayerLocked(x, y float64) *playerState {
	var best *playerState
	bestDist := 1e9
	for _, p := range e.players {
		if p.State != "alive" {
			continue
		}
		d := math.Hypot(p.X-x, p.Y-y)
		if d < bestDist {
			bestDist = d
			best = p
		}
	}
	return best
}
