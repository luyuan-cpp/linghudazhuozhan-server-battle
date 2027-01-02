package sim

import "github.com/luyuan-cpp/linghudazhuozhan-server-battle/internal/protocol"

func ValidPractice(req protocol.CreateRoomReq) bool {
	r := req.Practice
	if r == nil {
		return true
	}
	if len(r.Code) != 6 || r.Code[0] == '0' || req.Mode != "classic_pvp" ||
		len(req.Players) < 1 || len(req.Players) > 2 || req.SecondaryAffix != "" || req.GoldenDuelActive ||
		normalizeAffix(req.Affix) != req.Affix || normalizeBotDifficulty(req.BotDifficulty) != req.BotDifficulty {
		return false
	}
	for _, c := range r.Code {
		if c < '0' || c > '9' {
			return false
		}
	}
	for _, p := range req.Players {
		if p.TeamID != 1 {
			return false
		}
	}
	return (r.Seconds == 60 || r.Seconds == 90 || r.Seconds == 120) &&
		(r.Persona == personaRusher || r.Persona == personaFarmer || r.Persona == personaTrickster)
}

func (e *RoomEngine) AllowsAdvisor() bool {
	return e.practice == nil || e.practice.Advisor
}

func openingLine(persona string) string {
	switch persona {
	case personaRusher:
		return "中路见！慢一步就封路啦。"
	case personaFarmer:
		return "你去抢中路，我先开两箱。"
	default:
		return "这条路留给你，敢过来吗？"
	}
}

// Use the same needles, charge, shield and interrupt rules as the human team.
// Calls are answered on a later decision tick, leaving a window to interrupt.
func (e *RoomEngine) coordinateBotsLocked(p *playerState, danger bool) {
	ally := e.partnerLocked(p)
	if ally == nil || !ally.IsBot || !ally.Connected || p.State != "alive" {
		return
	}
	if ally.State == "trapped" {
		// Give an ally a moment to self-rescue. Save the last needle on a safe adjacent tile.
		distance := absInt(int(ally.X)-int(p.X)) + absInt(int(ally.Y)-int(p.Y))
		if ally.TrappedSec <= TrappedTTL-0.45 && (distance > 1 || danger) && e.squadActionLocked(p, "rescue") {
			e.emitBotCalloutLocked(p, "别急，我还有一根针！")
		}
		return
	}
	power := e.powers[p.TeamID]
	if power.Caller == ally.UserID && e.Tick < power.Deadline {
		if e.Tick >= power.Deadline-comboWindow+10 {
			e.squadActionLocked(p, "combo")
		}
		return
	}
	if power.Caller != "" && e.Tick < power.Deadline {
		return
	}
	// Pressure players break out early. Other styles keep the shield for a scare.
	if !danger && !power.Charged && (p.BotPersona != personaRusher || e.Tick < 12*TickRateHz) {
		return
	}
	if e.squadActionLocked(p, "combo") {
		e.emitBotCalloutLocked(p, "来，接我的双葫阵！")
	}
}
