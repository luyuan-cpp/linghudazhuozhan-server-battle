package sim

import "math"

// Offline tactical coach: tracks human spatial/pacing habits (center control vs edge farming,
// bubble tempo, pressure errors) and adapts bot strategy mid-match when no external free-LLM
// slow-brain directive has arrived recently. Strictly 0-P2W: never alters combat stats.

func (e *RoomEngine) sampleHumanHabitsLocked() {
	for _, p := range e.players {
		if p.IsBot || p.State != "alive" {
			continue
		}
		gx, gy := int(math.Floor(p.X)), int(math.Floor(p.Y))
		if gx >= 4 && gx <= GridW-5 && gy >= 3 && gy <= GridH-4 {
			e.humanCenterTicks++
		} else {
			e.humanEdgeTicks++
		}
	}
}

func (e *RoomEngine) classifyHumanStyleLocked() string {
	if e.ElapsedSec <= 8 {
		return "balanced"
	}
	bpm := float64(e.humanBubblesPlaced) / (e.ElapsedSec / 60.0)
	totalZone := e.humanCenterTicks + e.humanEdgeTicks
	centerRatio := 0.5
	if totalZone > 0 {
		centerRatio = float64(e.humanCenterTicks) / float64(totalZone)
	}
	switch {
	case e.humanTrappedCount >= 2:
		return "error_prone_under_pressure"
	case bpm >= 22:
		return "aggressive_spammer"
	case centerRatio >= 0.65:
		return "aggressive_mid"
	case centerRatio <= 0.30 && bpm <= 12:
		return "edge_farmer"
	case bpm <= 8:
		return "cautious_defensive"
	default:
		return "balanced"
	}
}

func (e *RoomEngine) maybeLocalHabitAdaptationLocked() {
	if e.ElapsedSec < 12.0 || e.ElapsedSec < e.localAdaptCD {
		return
	}
	e.localAdaptCD = e.ElapsedSec + 12.0
	// Yield to external free-LLM slow brain when it recently issued a directive.
	if e.lastLLMDirectiveAt > 0 && e.ElapsedSec-e.lastLLMDirectiveAt < 18.0 {
		return
	}
	style := e.classifyHumanStyleLocked()
	for _, p := range e.players {
		if !p.IsBot || p.State == "dead" || p.BotPersona == personaPartner {
			continue
		}
		switch style {
		case "edge_farmer", "cautious_defensive":
			p.BotAggression = math.Min(0.92, p.BotAggression+0.12)
			p.BotFarmBias = math.Max(0.30, p.BotFarmBias-0.08)
		case "aggressive_mid", "aggressive_spammer":
			p.BotPersona = personaTrickster
			p.BotTrapBias = math.Min(0.95, p.BotTrapBias+0.10)
		case "error_prone_under_pressure":
			p.BotAggression = math.Max(0.38, p.BotAggression-0.12)
		}
	}
	if e.boss.Active && e.boss.Phase == "active" {
		switch style {
		case "edge_farmer", "cautious_defensive":
			e.boss.Tactic = "flank_pressure"
		case "aggressive_mid":
			e.boss.Tactic = "zone_control"
		}
	}
}
