package sim

import "time"

const tacticalTTL = 18 * time.Second

// Movement and chip damage should not invalidate an entire strategy.
type objectiveState struct {
	wave, score1, score2 int
	boss                 string
	active, enraged      bool
	states               [4]string
	carrying             [4]bool
}
type tacticalGuard struct {
	sampled   time.Time
	tick      int
	objective objectiveState
}
type savedStrategy struct {
	bot                            *playerState
	persona                        string
	aggression, farm, trap, rescue float64
}
type tacticalOverride struct {
	guard      tacticalGuard
	bots       []savedStrategy
	bossTactic string
}

func (e *RoomEngine) objectiveLocked() objectiveState {
	s := objectiveState{wave: e.Wave, score1: e.Team1Score, score2: e.Team2Score, boss: e.boss.ID, active: e.boss.Active, enraged: e.boss.Enraged}
	for i, p := range e.players {
		s.states[i] = p.State
		s.carrying[i] = p.CarryingBun
	}
	return s
}

func (e *RoomEngine) captureGuardLocked() tacticalGuard {
	return tacticalGuard{time.Now(), e.Tick, e.objectiveLocked()}
}

func (e *RoomEngine) currentLocked(g tacticalGuard) bool {
	return e.Phase == "running" && g.tick <= e.Tick && e.Tick-g.tick < int(tacticalTTL/time.Second)*TickRateHz &&
		time.Since(g.sampled) < tacticalTTL && g.objective == e.objectiveLocked()
}

// ApplyIfCurrent holds the simulation lock through validation and application.
// Late replies never start a fresh lifetime or emit stale events.
func (e *RoomEngine) ApplyIfCurrent(d TacticalDigest, dir TacticalDirective) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.expireTacticsLocked()
	if d.RoomID != e.RoomID || d.Mode != e.Mode || !e.currentLocked(d.guard) ||
		(e.tactical != nil && !d.guard.sampled.After(e.tactical.guard.sampled)) {
		return false
	}
	return e.applyTacticsLocked(d.guard, dir)
}

func (e *RoomEngine) expireTacticsLocked() {
	if e.tactical != nil && !e.currentLocked(e.tactical.guard) {
		e.clearTacticsLocked()
		e.localAdaptCD = 0
	}
}

func (e *RoomEngine) clearTacticsLocked() {
	old := e.tactical
	if old == nil {
		return
	}
	for _, s := range old.bots {
		p := s.bot
		p.BotPersona, p.BotAggression, p.BotFarmBias, p.BotTrapBias, p.BotRescueBias = s.persona, s.aggression, s.farm, s.trap, s.rescue
	}
	if e.boss.ID == old.guard.objective.boss && e.Wave == old.guard.objective.wave {
		e.boss.Tactic = old.bossTactic
	}
	e.tactical = nil
}
