package sim

import (
	"fmt"
	"math"
)

// Human-like fast-brain AI for 15x13 20Hz bubble combat.
// Strictly 0-P2W: bots share identical base stats with humans and never cheat speed/power/bubbles.

const (
	personaRusher    = "rusher"
	personaFarmer    = "farmer"
	personaTrickster = "trickster"
	personaPartner   = "partner"
)

type perceivedActor struct {
	UserID   string
	TeamID   int
	X        float64
	Y        float64
	Facing   string
	State    string
	HasBun   bool
	Observed float64
}

type TacticalDirective struct {
	Persona    string  `json:"persona"`
	Aggression float64 `json:"aggression"`
	FarmBias   float64 `json:"farm_bias"`
	TrapBias   float64 `json:"trap_bias"`
	RescueBias float64 `json:"rescue_bias"`
	BossTactic string  `json:"boss_tactic"`
	Emote      string  `json:"emote"`
	Callout    string  `json:"callout"`
}

type botDifficultyProfile struct {
	chainDepth       int
	perceiveInterval float64
	reactMin         float64
	reactSpan        float64
	dangerReactCap   float64
	suboptimalChance float64
	escapeMargin     float64
	needleMin        float64
	needleSpan       float64
	chokeTrapEnabled bool
}

func (e *RoomEngine) botProfileLocked() botDifficultyProfile {
	var prof botDifficultyProfile
	switch e.BotDifficulty {
	case "casual":
		prof = botDifficultyProfile{
			chainDepth:       1,
			perceiveInterval: 0.30,
			reactMin:         0.25,
			reactSpan:        0.22,
			dangerReactCap:   0.20,
			suboptimalChance: 0.26,
			escapeMargin:     0.32,
			needleMin:        0.70,
			needleSpan:       0.85,
			chokeTrapEnabled: false,
		}
	case "master":
		prof = botDifficultyProfile{
			chainDepth:       -1, // Full chain-detonation horizon for master opponents.
			perceiveInterval: 0.12,
			reactMin:         0.11,
			reactSpan:        0.11,
			dangerReactCap:   0.09,
			suboptimalChance: 0.04,
			escapeMargin:     0.18,
			needleMin:        0.38,
			needleSpan:       0.48,
			chokeTrapEnabled: true,
		}
	default: // normal
		prof = botDifficultyProfile{
			chainDepth:       2,
			perceiveInterval: 0.20,
			reactMin:         0.17,
			reactSpan:        0.19,
			dangerReactCap:   0.14,
			suboptimalChance: 0.14,
			escapeMargin:     0.25,
			needleMin:        0.50,
			needleSpan:       0.75,
			chokeTrapEnabled: true,
		}
	}
	// Subtle flow-preserving DDA for casual/normal only (strictly 0-P2W: never touches combat stats).
	if e.Mode != "coop_expedition" && e.BotDifficulty != "master" && e.humanTrappedCount >= 2 {
		prof.reactMin += 0.05
		prof.suboptimalChance = math.Min(0.35, prof.suboptimalChance+0.08)
	}
	return prof
}

type TacticalDigest struct {
	guard           tacticalGuard // server-only, excluded from JSON
	RoomID          string        `json:"room_id"`
	Mode            string        `json:"mode"`
	BotDifficulty   string        `json:"bot_difficulty"`
	Chapter         string        `json:"chapter,omitempty"`
	RemainingSec    float64       `json:"remaining_sec"`
	Wave            int           `json:"wave"`
	Team1Score      int           `json:"team1_score"`
	Team2Score      int           `json:"team2_score"`
	BossActive      bool          `json:"boss_active"`
	BossHP          int           `json:"boss_hp,omitempty"`
	BossMaxHP       int           `json:"boss_max_hp,omitempty"`
	MinionsAlive    int           `json:"minions_alive"`
	CratesLeft      int           `json:"crates_left"`
	PickupsOnGround int           `json:"pickups_on_ground"`
	HumanStyle      string        `json:"human_style"`
	BotSummary      []string      `json:"bot_summary"`
	HasBots         bool          `json:"has_bots"`
}

var humanlikeBotNames = []string{
	"青松道友",
	"云游竹客",
	"玄元锦鲤",
	"踏雪听风",
	"赤焰小仙",
	"玉衡散人",
	"灯下问茶",
	"长乐书生",
}

func (e *RoomEngine) pickBotNickname(slot int) string {
	idx := (int(e.rng%uint64(len(humanlikeBotNames))) + slot) % len(humanlikeBotNames)
	return humanlikeBotNames[idx]
}

// pickBotCosmeticBubble assigns a 0-P2W cosmetic bubble look so演武 bots resemble real players visually.
func (e *RoomEngine) pickBotCosmeticBubble(slot int) string {
	skins := [3]string{"", "1189", "1445"}
	idx := (int((e.rng>>8)%uint64(len(skins))) + slot) % len(skins)
	return skins[idx]
}

func (e *RoomEngine) initBotPersona(p *playerState, persona string) {
	if persona == "" {
		pool := []string{personaRusher, personaFarmer, personaTrickster}
		persona = pool[int(e.randFloat()*float64(len(pool)))%len(pool)]
	}
	p.BotPersona = persona
	p.BotTargetX = -1
	p.BotTargetY = -1
	// Small warm-up window so bots behave like humans scanning the board at match start.
	p.BotCooldown = 0.55 + e.randFloat()*0.30
	p.BotEmoteCD = 1.4 + e.randFloat()*1.5
	switch persona {
	case personaRusher:
		p.BotAggression = 0.85
		p.BotFarmBias = 0.42
		p.BotTrapBias = 0.72
		p.BotRescueBias = 0.65
	case personaFarmer:
		p.BotAggression = 0.45
		p.BotFarmBias = 0.90
		p.BotTrapBias = 0.82
		p.BotRescueBias = 0.75
	case personaTrickster:
		p.BotAggression = 0.68
		p.BotFarmBias = 0.58
		p.BotTrapBias = 0.92
		p.BotRescueBias = 0.72
	case personaPartner:
		p.BotAggression = 0.62
		p.BotFarmBias = 0.55
		p.BotTrapBias = 0.78
		p.BotRescueBias = 1.00
	default:
		p.BotPersona = personaTrickster
		p.BotAggression = 0.65
		p.BotFarmBias = 0.60
		p.BotTrapBias = 0.75
		p.BotRescueBias = 0.75
	}
}

// updateDelayedPerceptionLocked refreshes a slightly lagged view of human players
// so AI reacts naturally rather than reading the exact frame a player presses a key.
func (e *RoomEngine) updateDelayedPerceptionLocked(interval float64) {
	if e.perceivedHumans == nil {
		e.perceivedHumans = make(map[string]perceivedActor)
	}
	e.perceiveCD -= TickDt
	if e.perceiveCD > 0 && len(e.perceivedHumans) > 0 {
		return
	}
	if interval <= 0 {
		interval = 0.20
	}
	e.perceiveCD = interval
	for _, p := range e.players {
		e.perceivedHumans[p.UserID] = perceivedActor{
			UserID:   p.UserID,
			TeamID:   p.TeamID,
			X:        p.X,
			Y:        p.Y,
			Facing:   p.Facing,
			State:    p.State,
			HasBun:   p.CarryingBun,
			Observed: e.ElapsedSec,
		}
	}
}

// computeBlastFieldLocked builds a full chain-propagated time-to-blast grid [GridH][GridW].
func (e *RoomEngine) computeBlastFieldLocked(extraBubble *bubbleState) [GridH][GridW]float64 {
	return e.computeBlastFieldDepthLocked(extraBubble, -1)
}

// computeBlastFieldDepthLocked builds a time-to-blast grid [GridH][GridW] considering walls, crates,
// sliding kicked bubbles, active flames (0.0), and bounded chain-detonation propagation depth.
// maxChainHops < 0 computes full fixed-point propagation; 1 simulates casual humans who read direct blasts
// plus immediate 1-hop chains without pre-solving deep multi-bomb traps.
func (e *RoomEngine) computeBlastFieldDepthLocked(extraBubble *bubbleState, maxChainHops int) [GridH][GridW]float64 {
	var field [GridH][GridW]float64
	inf := math.Inf(1)
	for y := 0; y < GridH; y++ {
		for x := 0; x < GridW; x++ {
			field[y][x] = inf
		}
	}
	for _, f := range e.flames {
		if inBounds(f.GridX, f.GridY) {
			field[f.GridY][f.GridX] = 0
		}
	}

	type simB struct {
		gx, gy int
		power  int
		fuse   float64
		slide  string
	}
	list := make([]simB, 0, len(e.bubbles)+1)
	for _, b := range e.bubbles {
		f := b.FuseSec
		if f < 0.05 {
			f = 0.05
		}
		list = append(list, simB{gx: b.GridX, gy: b.GridY, power: b.Power, fuse: f, slide: b.SlidingDir})
	}
	if extraBubble != nil {
		list = append(list, simB{
			gx: extraBubble.GridX, gy: extraBubble.GridY,
			power: extraBubble.Power, fuse: extraBubble.FuseSec, slide: extraBubble.SlidingDir,
		})
	}

	// Predict sliding bubbles' likely resting tile along their trajectory.
	for i := range list {
		if list[i].slide == "" {
			continue
		}
		dx, dy := dirDelta(list[i].slide)
		maxSteps := int(math.Ceil(9.0 * math.Min(list[i].fuse, 0.8)))
		cx, cy := list[i].gx, list[i].gy
		for s := 1; s <= maxSteps; s++ {
			nx, ny := cx+dx, cy+dy
			if !inBounds(nx, ny) || e.grid[ny][nx] != tileEmpty {
				break
			}
			// Mark path tiles with a conservative short danger time.
			tArrive := float64(s) / 9.0
			if tArrive < field[ny][nx] {
				field[ny][nx] = math.Min(list[i].fuse, tArrive+0.35)
			}
			cx, cy = nx, ny
		}
		list[i].gx, list[i].gy = cx, cy
	}

	dirs := [4][2]int{{0, -1}, {0, 1}, {1, 0}, {-1, 0}}

	// Propagate chain-detonation times up to maxChainHops (or fixed point if < 0).
	maxIters := len(list)
	if maxChainHops >= 0 && maxChainHops < maxIters {
		maxIters = maxChainHops
	}
	for iter := 0; iter < maxIters; iter++ {
		changed := false
		prevFuse := make([]float64, len(list))
		for i := range list {
			prevFuse[i] = list[i].fuse
		}
		for i := range list {
			bi := list[i]
			srcFuse := prevFuse[i]
			for _, d := range dirs {
				for step := 1; step <= bi.power; step++ {
					tx := bi.gx + d[0]*step
					ty := bi.gy + d[1]*step
					if !inBounds(tx, ty) || e.grid[ty][tx] == tileWall {
						break
					}
					for j := range list {
						if i != j && list[j].gx == tx && list[j].gy == ty && srcFuse < list[j].fuse {
							list[j].fuse = srcFuse
							changed = true
						}
					}
					if e.grid[ty][tx] == tileCrate {
						break
					}
				}
			}
		}
		if !changed {
			break
		}
	}

	// Stamp final blast times onto grid.
	for _, b := range list {
		if inBounds(b.gx, b.gy) && b.fuse < field[b.gy][b.gx] {
			field[b.gy][b.gx] = b.fuse
		}
		for _, d := range dirs {
			for step := 1; step <= b.power; step++ {
				tx := b.gx + d[0]*step
				ty := b.gy + d[1]*step
				if !inBounds(tx, ty) || e.grid[ty][tx] == tileWall {
					break
				}
				if b.fuse < field[ty][tx] {
					field[ty][tx] = b.fuse
				}
				if e.grid[ty][tx] == tileCrate {
					break
				}
			}
		}
	}
	return field
}

type bfsResult struct {
	dist     [GridH][GridW]int
	firstDir [GridH][GridW]string
}

// bfsReachableLocked runs a fast grid BFS from (sx, sy), refusing tiles that will explode
// before or right as the player reaches them.
func (e *RoomEngine) bfsReachableLocked(p *playerState, sx, sy int, field *[GridH][GridW]float64, extraBlockX, extraBlockY int, safetyMargin float64) bfsResult {
	var res bfsResult
	for y := 0; y < GridH; y++ {
		for x := 0; x < GridW; x++ {
			res.dist[y][x] = -1
		}
	}
	if !inBounds(sx, sy) {
		return res
	}
	type node struct{ x, y int }
	queue := make([]node, 0, 96)
	res.dist[sy][sx] = 0
	queue = append(queue, node{sx, sy})

	dirs := [4]string{"N", "S", "E", "W"}
	speed := p.Speed
	if speed < 1.0 {
		speed = BaseSpeed
	}

	for head := 0; head < len(queue); head++ {
		cur := queue[head]
		curDist := res.dist[cur.y][cur.x]
		for _, d := range dirs {
			dx, dy := dirDelta(d)
			nx, ny := cur.x+dx, cur.y+dy
			if !inBounds(nx, ny) || res.dist[ny][nx] >= 0 {
				continue
			}
			if nx == extraBlockX && ny == extraBlockY {
				continue
			}
			if !e.isWalkableFor(p, nx, ny) {
				continue
			}
			// Avoid walking directly into active flames or imminent blast.
			arrivalSec := float64(curDist+1) / speed
			if field[ny][nx] <= arrivalSec+safetyMargin {
				continue
			}
			// Also avoid stepping directly on top of a coop minion.
			if e.Mode == "coop_expedition" && e.hasMinionNear(nx, ny, 0.75) {
				continue
			}
			res.dist[ny][nx] = curDist + 1
			if curDist == 0 {
				res.firstDir[ny][nx] = d
			} else {
				res.firstDir[ny][nx] = res.firstDir[cur.y][cur.x]
			}
			queue = append(queue, node{nx, ny})
		}
	}
	return res
}

func (e *RoomEngine) hasMinionNear(gx, gy int, radius float64) bool {
	cx, cy := float64(gx)+0.5, float64(gy)+0.5
	for _, m := range e.minions {
		if math.Hypot(m.X-cx, m.Y-cy) <= radius {
			return true
		}
	}
	if e.boss.Active && e.boss.Phase == "active" {
		if math.Hypot(e.boss.X-cx, e.boss.Y-cy) <= 1.2 {
			return true
		}
	}
	return false
}

// canEscapeIfPlaceBubbleLocked checks whether placing a bubble at (gx, gy) still leaves
// at least one completely safe reachable tile before detonation. Eliminates silly bot suicides.
func (e *RoomEngine) canEscapeIfPlaceBubbleLocked(p *playerState, gx, gy int) bool {
	if !inBounds(gx, gy) || e.grid[gy][gx] != tileEmpty || e.hasBubbleAt(gx, gy) {
		return false
	}
	owned := 0
	for _, b := range e.bubbles {
		if b.OwnerID == p.UserID {
			owned++
		}
	}
	if owned >= p.MaxBubbles {
		return false
	}
	fuse := 2.5
	if e.hasAffix("chain_fire") {
		fuse = 2.1
	}
	hypothetical := &bubbleState{
		OwnerID: p.UserID,
		GridX:   gx,
		GridY:   gy,
		Power:   p.Power,
		FuseSec: fuse,
	}
	field := e.computeBlastFieldLocked(hypothetical)
	// Can leave the placed bubble tile (PassUsers allows exiting), but cannot re-enter it.
	bfs := e.bfsReachableLocked(p, gx, gy, &field, -1, -1, 0.30)
	for y := 1; y < GridH-1; y++ {
		for x := 1; x < GridW-1; x++ {
			if (x != gx || y != gy) && bfs.dist[y][x] > 0 && math.IsInf(field[y][x], 1) {
				if float64(bfs.dist[y][x])/p.Speed+0.42 < field[gy][gx] {
					return true
				}
			}
		}
	}
	return false
}

func (e *RoomEngine) emitBotEmoteLocked(p *playerState, emoteID string) {
	if (e.practice != nil && !e.practice.Banter) || p.BotEmoteCD > 0 || emoteID == "" {
		return
	}
	p.LastEmote = emoteID
	p.BotEmoteCD = 7.0 + e.randFloat()*5.0
	e.pushEvent("emote", p.UserID, emoteID)
}

func (e *RoomEngine) emitBotCalloutLocked(p *playerState, text string) {
	if (e.practice != nil && !e.practice.Banter) || p == nil || text == "" || e.ElapsedSec < e.llmCalloutCD {
		return
	}
	runes := []rune(text)
	if len(runes) > 28 {
		text = string(runes[:28])
	}
	e.llmCalloutCD = e.ElapsedSec + 8.0
	e.pushEvent("ai_callout", p.UserID, text)
}

func (e *RoomEngine) stepBotsLocked() {
	prof := e.botProfileLocked()
	e.updateDelayedPerceptionLocked(prof.perceiveInterval)
	e.sampleHumanHabitsLocked()
	e.maybeLocalHabitAdaptationLocked()
	field := e.computeBlastFieldDepthLocked(nil, prof.chainDepth)

	for _, p := range e.players {
		if !p.IsBot || p.State == "dead" {
			continue
		}
		if p.BotEmoteCD > 0 {
			p.BotEmoteCD -= TickDt
		}
		if !p.BotOpenGreeted && e.ElapsedSec >= 1.4 && p.State == "alive" {
			p.BotOpenGreeted = true
			if e.practice != nil {
				e.emitBotCalloutLocked(p, openingLine(p.BotPersona))
			}
			if e.randFloat() < 0.70 {
				e.emitBotEmoteLocked(p, "spring_greet")
			}
		}

		// Human-like trapped needle decision: never 0ms instant pop!
		if p.State == "trapped" {
			e.stepBotTrappedLocked(p, prof)
			continue
		}
		// Reset trapped needle timer while alive.
		p.BotNeedleDelay = 0

		// Optional short human hesitation pause when completely safe.
		gx, gy := int(math.Floor(p.X)), int(math.Floor(p.Y))
		inDangerNow := inBounds(gx, gy) && field[gy][gx] <= 1.75
		if p.BotPauseSec > 0 && !inDangerNow {
			p.BotPauseSec -= TickDt
			p.MoveDir = ""
			continue
		}

		p.BotCooldown -= TickDt
		if p.BotCooldown > 0 && !inDangerNow {
			continue
		}

		// Urgent danger overrides slow reaction cooldown after a brief human twitch window.
		if inDangerNow && p.BotCooldown > prof.dangerReactCap {
			p.BotCooldown = prof.dangerReactCap
			continue
		}

		// Set next variable human-like decision interval based on difficulty profile.
		if inDangerNow {
			p.BotCooldown = math.Max(0.08, prof.dangerReactCap*0.85) + e.randFloat()*0.08
		} else {
			p.BotCooldown = prof.reactMin + e.randFloat()*prof.reactSpan
		}

		if e.practice != nil && e.squad {
			e.coordinateBotsLocked(p, inDangerNow)
		}
		e.decideBotActionLocked(p, gx, gy, &field, prof)
	}
}

func (e *RoomEngine) stepBotTrappedLocked(p *playerState, prof botDifficultyProfile) {
	if p.BotNeedleDelay <= 0 {
		// Initialize human reaction delay on first trapped tick based on difficulty profile.
		p.BotNeedleDelay = prof.needleMin + e.randFloat()*prof.needleSpan
		if e.randFloat() < 0.45 {
			e.emitBotEmoteLocked(p, "sweat")
		}
	}
	p.BotNeedleDelay -= TickDt
	if p.Needles <= 0 || p.BotNeedleDelay > 0 {
		return
	}

	// Smart human thrift: if a teammate is close enough to rescue and no enemy is rushing to pop, save the needle!
	teammateComing := false
	enemyThreat := false
	for _, other := range e.players {
		if other == p || other.State != "alive" {
			continue
		}
		d := math.Hypot(other.X-p.X, other.Y-p.Y)
		if other.TeamID == p.TeamID && d <= 4.2 {
			teammateComing = true
		} else if other.TeamID != p.TeamID && d <= 2.8 {
			enemyThreat = true
		}
	}
	if teammateComing && !enemyThreat && p.TrappedSec > 1.35 {
		// Wait for rescue!
		return
	}

	p.Needles--
	p.State = "alive"
	p.TrappedSec = 0
	p.BotNeedleDelay = 0
	e.pushEvent("needle_escape", p.UserID, "铜针自救脱困")
}

// chooseBestEscapeDirLocked picks the first step toward the safest reachable tile (preferring full safety + pickup).
func (e *RoomEngine) chooseBestEscapeDirLocked(p *playerState, gx, gy int, field *[GridH][GridW]float64, bfs *bfsResult) string {
	bestDir := ""
	bestScore := -1e9
	for y := 1; y < GridH-1; y++ {
		for x := 1; x < GridW-1; x++ {
			d := bfs.dist[y][x]
			if d <= 0 {
				continue
			}
			sc := -float64(d) * 3.0
			if math.IsInf(field[y][x], 1) {
				sc += 100.0
			} else {
				sc += field[y][x] * 12.0
			}
			// Prefer safe tiles that also have a pickup on them ("greedy human escape").
			if e.hasPickupAt(x, y) {
				sc += 6.0
			}
			if sc > bestScore {
				bestScore = sc
				bestDir = bfs.firstDir[y][x]
			}
		}
	}
	if bestDir != "" {
		return bestDir
	}
	// Last-resort step to any walkable adjacent tile with higher blast time.
	for _, d := range [4]string{"N", "S", "E", "W"} {
		dx, dy := dirDelta(d)
		nx, ny := gx+dx, gy+dy
		if e.isWalkableFor(p, nx, ny) && field[ny][nx] > field[gy][gx] {
			return d
		}
	}
	return ""
}

// applyBotMoveDirLocked relies on the engine's per-tick bilateral corner slider to round corners cleanly
// without overshooting during BotCooldown intervals.
func (e *RoomEngine) applyBotMoveDirLocked(p *playerState, gx, gy int, dir string, field *[GridH][GridW]float64) {
	if dir == "" {
		p.MoveDir = ""
		return
	}
	_ = gx
	_ = gy
	_ = field
	p.MoveDir = dir
	p.Facing = dir
}

type scoredGoal struct {
	intent string
	tx, ty int
	score  float64
	dir    string
}

func (e *RoomEngine) decideBotActionLocked(p *playerState, gx, gy int, field *[GridH][GridW]float64, prof botDifficultyProfile) {
	bfs := e.bfsReachableLocked(p, gx, gy, field, -1, -1, prof.escapeMargin)

	// 1. Escape mode: if current tile is doomed soon, find nearest completely safe tile.
	if field[gy][gx] <= 1.65 {
		bestDir := e.chooseBestEscapeDirLocked(p, gx, gy, field, &bfs)
		if bestDir != "" {
			e.applyBotMoveDirLocked(p, gx, gy, bestDir, field)
			p.BotIntent = "escape"
			if field[gy][gx] <= 0.60 && e.randFloat() < 0.18 {
				e.emitBotEmoteLocked(p, "sweat")
			}
			return
		}
		return
	}

	// 2. Opportunistic mode skills (kick bubble / push box / map trigger) when safe.
	if e.tryBotModeSkillLocked(p, gx, gy, field) {
		return
	}

	// 3. Evaluate candidate goals via Utility scoring + Commitment hysteresis + match-phase pacing.
	earlyPhase := e.ElapsedSec < 22.0
	latePhase := e.RemainingSec <= 35.0
	candidates := make([]scoredGoal, 0, 24)
	addCandidate := func(intent string, tx, ty int, baseScore float64) {
		if !inBounds(tx, ty) {
			return
		}
		dist := bfs.dist[ty][tx]
		if dist < 0 {
			return
		}
		dir := bfs.firstDir[ty][tx]
		// Hysteresis bonus prevents robotic oscillation between similar-value targets.
		if p.BotIntent == intent && p.BotTargetX == tx && p.BotTargetY == ty && e.ElapsedSec < p.BotCommitUntil {
			baseScore *= 1.30
		}
		// Distance decay
		score := baseScore - float64(dist)*2.4
		candidates = append(candidates, scoredGoal{intent: intent, tx: tx, ty: ty, score: score, dir: dir})
	}

	// 3a. Rescue trapped teammates (highest human priority when reachable in time!).
	for _, ally := range e.players {
		if ally == p || ally.TeamID != p.TeamID || ally.State != "trapped" {
			continue
		}
		ax, ay := int(math.Floor(ally.X)), int(math.Floor(ally.Y))
		if inBounds(ax, ay) && bfs.dist[ay][ax] >= 0 {
			eta := float64(bfs.dist[ay][ax]) / p.Speed
			if eta < ally.TrappedSec-0.25 {
				bonus := 110.0 * (0.65 + 0.55*p.BotRescueBias)
				if !ally.IsBot {
					bonus += 25.0 // Partner AI prioritizes saving human teammate!
				}
				addCandidate("rescue", ax, ay, bonus)
			}
		}
	}

	// 3b. Pop trapped enemies.
	for _, foe := range e.players {
		if foe.TeamID == p.TeamID || foe.State != "trapped" {
			continue
		}
		fx, fy := int(math.Floor(foe.X)), int(math.Floor(foe.Y))
		if inBounds(fx, fy) && bfs.dist[fy][fx] >= 0 {
			eta := float64(bfs.dist[fy][fx]) / p.Speed
			if eta < foe.TrappedSec-0.2 {
				addCandidate("pop_enemy", fx, fy, 95.0*(0.7+0.5*p.BotAggression))
			}
		}
	}

	// 3c. Bun Grab mode objective (deliver, grab, escort ally carrier, or intercept enemy carrier).
	if e.Mode == "bun_grab" {
		if p.CarryingBun {
			goalX, goalY := spawnPoints[0][0], spawnPoints[0][1]
			if p.TeamID == 2 {
				goalX, goalY = spawnPoints[1][0], spawnPoints[1][1]
			}
			addCandidate("deliver_bun", goalX, goalY, 130.0)
		} else {
			for _, bun := range e.buns {
				if bun.HolderID == "" {
					addCandidate("grab_bun", bun.GridX, bun.GridY, 92.0)
				} else if holder, ok := e.byUser[bun.HolderID]; ok && holder.State == "alive" {
					if holder.TeamID != p.TeamID {
						// Intercept predicted path of opposing bun carrier.
						ix, iy := e.predictTile(holder, 1)
						addCandidate("intercept_bun", ix, iy, 88.0*(0.7+0.5*p.BotAggression))
					} else if holder != p {
						// Escort allied bun carrier by screening near their lane.
						ex, ey := e.nearestReachableTo(&bfs, int(math.Floor(holder.X)), int(math.Floor(holder.Y)))
						if ex >= 0 {
							addCandidate("escort_bun", ex, ey, 84.0*(0.7+0.4*p.BotRescueBias))
						}
					}
				}
			}
		}
	}

	if e.Mode == "box_push" {
		for y := 1; y < GridH-1; y++ {
			for x := 1; x < GridW-1; x++ {
				if e.grid[y][x] != tileCrate {
					continue
				}
				for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
					px, py := x-d[0], y-d[1]
					nx, ny := x+d[0], y+d[1]
					if inBounds(px, py) && inBounds(nx, ny) && bfs.dist[py][px] >= 0 && e.grid[ny][nx] == tileEmpty {
						addCandidate("push_setup", px, py, 64.0*(0.7+0.3*p.BotAggression))
					}
				}
			}
		}
	}

	// 3d. Pickups (dynamically weighted by stat hunger; partner yields nearby drops to weaker human).
	for _, pk := range e.pickups {
		if !inBounds(pk.GridX, pk.GridY) || bfs.dist[pk.GridY][pk.GridX] < 0 {
			continue
		}
		if p.BotPersona == personaPartner && e.humanNearbyNeedsPickup(p, pk) {
			continue
		}
		need := 48.0
		switch pk.Kind {
		case "speed":
			if p.Speed < BaseSpeed+0.9 {
				need = 74.0
			} else if p.Speed >= MaxSpeed-0.1 {
				need = 15.0
			}
		case "capacity":
			if p.MaxBubbles < 4 {
				need = 70.0
			} else if p.MaxBubbles >= MaxBubbles {
				need = 15.0
			}
		case "power":
			if p.Power < 4 {
				need = 66.0
			} else if p.Power >= MaxPower {
				need = 15.0
			}
		case "needle":
			if p.Needles == 0 {
				need = 72.0
			} else {
				need = 42.0
			}
		}
		addCandidate("pickup", pk.GridX, pk.GridY, need*(0.65+0.60*p.BotFarmBias))
	}

	// 3e. Crate farming (strong early game, fades once powered up or in late-match climax).
	powerMaturity := float64(p.MaxBubbles-BaseBubbles)*0.18 + float64(p.Power-BasePower)*0.15
	farmDrive := math.Max(0.25, 1.0-powerMaturity) * p.BotFarmBias
	if earlyPhase {
		farmDrive *= 1.18
	} else if latePhase {
		farmDrive *= 0.65
	}
	bestCrateX, bestCrateY, bestCrateScore := -1, -1, -1e9
	for y := 1; y < GridH-1; y++ {
		for x := 1; x < GridW-1; x++ {
			if bfs.dist[y][x] < 0 || !math.IsInf(field[y][x], 1) {
				continue
			}
			adjCrates := e.countAdjacentCrates(x, y)
			if adjCrates == 0 {
				continue
			}
			sc := float64(adjCrates)*16.0 - float64(bfs.dist[y][x])*2.8
			if sc > bestCrateScore {
				bestCrateScore = sc
				bestCrateX, bestCrateY = x, y
			}
		}
	}
	if bestCrateX >= 0 {
		addCandidate("farm_crate", bestCrateX, bestCrateY, (52.0+bestCrateScore*0.5)*farmDrive)
	}

	// 3f. Combat harassment / corner trapping against opponents (using delayed perception!).
	if e.Mode != "coop_expedition" {
		for _, foe := range e.players {
			if foe.TeamID == p.TeamID || foe.State != "alive" {
				continue
			}
			obs, ok := e.perceivedHumans[foe.UserID]
			if !ok {
				obs = perceivedActor{X: foe.X, Y: foe.Y, Facing: foe.Facing}
			}
			fx, fy := int(math.Floor(obs.X)), int(math.Floor(obs.Y))
			// Predict 1 tile ahead along enemy facing for corner interception.
			dx, dy := dirDelta(obs.Facing)
			leadX, leadY := fx+dx, fy+dy
			if !inBounds(leadX, leadY) || e.grid[leadY][leadX] != tileEmpty {
				leadX, leadY = fx, fy
			}
			// Pick best walkable ambush tile near lead position.
			ambX, ambY := e.nearestReachableTo(&bfs, leadX, leadY)
			if ambX >= 0 {
				pressure := 58.0 + 36.0*p.BotAggression + 18.0*powerMaturity
				if earlyPhase && p.BotPersona != personaRusher {
					pressure *= 0.85
				}
				if latePhase {
					pressure += 22.0
				}
				if prof.chokeTrapEnabled && e.countOpenNeighbors(fx, fy) <= 2 {
					pressure += 14.0 // Spot cornered enemy like a sharp human player.
				}
				addCandidate("harass", ambX, ambY, pressure)
			}
		}
	} else {
		// 3g. Coop expedition PVE targets: minions, boss lead-trapping, and map triggers to stun boss!
		for _, m := range e.minions {
			mx, my := int(math.Floor(m.X+m.DirX*0.8)), int(math.Floor(m.Y+m.DirY*0.8))
			ax, ay := e.nearestReachableTo(&bfs, mx, my)
			if ax >= 0 {
				addCandidate("hunt_minion", ax, ay, 72.0*(0.7+0.4*p.BotAggression))
			}
		}
		if e.boss.Active && e.boss.Phase == "active" {
			// Lead boss movement direction to place bombs in its path.
			leadX := int(math.Floor(e.boss.X + e.boss.PatrolDir*1.8))
			leadY := int(math.Floor(e.boss.Y))
			ax, ay := e.nearestReachableTo(&bfs, leadX, leadY)
			if ax >= 0 {
				addCandidate("hunt_boss", ax, ay, 82.0*(0.75+0.35*p.BotAggression))
			}
			// Partner AI actively hits map triggers to stun enraged/telegraphing boss!
			if e.boss.StunImmunitySec <= 0 {
				for _, tr := range e.triggers {
					if bfs.dist[tr.GridY][tr.GridX] >= 0 {
						trigScore := 76.0
						if e.boss.TelegraphSec > 0 || e.boss.Enraged {
							trigScore = 96.0
						}
						addCandidate("hit_trigger", tr.GridX, tr.GridY, trigScore)
					}
				}
			}
		}
	}

	if len(candidates) == 0 {
		p.MoveDir = ""
		return
	}

	// Pick top goal (with difficulty-scaled human imperfection when top-2 scores are close).
	bestIdx := 0
	secondIdx := -1
	for i := 1; i < len(candidates); i++ {
		if candidates[i].score > candidates[bestIdx].score {
			secondIdx = bestIdx
			bestIdx = i
		} else if secondIdx < 0 || candidates[i].score > candidates[secondIdx].score {
			secondIdx = i
		}
	}
	chosen := candidates[bestIdx]
	if secondIdx >= 0 && candidates[bestIdx].score-candidates[secondIdx].score < 10.0 && e.randFloat() < prof.suboptimalChance {
		chosen = candidates[secondIdx]
	}

	// Update commitment if target changed.
	if p.BotIntent != chosen.intent || p.BotTargetX != chosen.tx || p.BotTargetY != chosen.ty {
		p.BotIntent = chosen.intent
		p.BotTargetX = chosen.tx
		p.BotTargetY = chosen.ty
		p.BotCommitUntil = e.ElapsedSec + 1.8 + e.randFloat()*1.6
	}

	// 4. Decide whether to place a bubble right now (strictly gated by escape check & warm-up).
	if e.ElapsedSec >= 0.70 && e.shouldBotPlaceBubbleLocked(p, gx, gy, chosen.intent, prof) {
		if e.canEscapeIfPlaceBubbleLocked(p, gx, gy) {
			if e.placeBubbleLocked(p) {
				// Immediately turn into the true safest escape lane (never pick a dead-end neighbor).
				newField := e.computeBlastFieldDepthLocked(nil, prof.chainDepth)
				newBFS := e.bfsReachableLocked(p, gx, gy, &newField, -1, -1, prof.escapeMargin*0.9)
				if escDir := e.chooseBestEscapeDirLocked(p, gx, gy, &newField, &newBFS); escDir != "" {
					e.applyBotMoveDirLocked(p, gx, gy, escDir, &newField)
					p.BotIntent = "escape"
					return
				}
			}
		}
	}

	// 5. Execute chosen movement (with occasional human micro-pause/baiting when safe).
	if chosen.intent == "hit_trigger" && absInt(chosen.tx-gx)+absInt(chosen.ty-gy) <= 2 {
		e.activateNearestTriggerLocked(p)
		return
	}
	if chosen.dir != "" {
		// Occasional brief hesitation/baiting pause for trickster/human feel.
		if chosen.intent == "harass" && p.BotPersona == personaTrickster && e.randFloat() < 0.08 {
			p.BotPauseSec = 0.14 + e.randFloat()*0.10
			p.MoveDir = ""
			return
		}
		e.applyBotMoveDirLocked(p, gx, gy, chosen.dir, field)
	} else {
		p.MoveDir = ""
	}
}

func (e *RoomEngine) shouldBotPlaceBubbleLocked(p *playerState, gx, gy int, intent string, prof botDifficultyProfile) bool {
	// Never waste bubbles while rushing to rescue a teammate or carrying the bun home.
	if intent == "rescue" || intent == "deliver_bun" {
		return false
	}
	// Adjacent crate while farming.
	if intent == "farm_crate" && e.countAdjacentCrates(gx, gy) > 0 {
		return true
	}
	// Combat: place if an enemy is within blast cross, corner choke, or double-bubble lane trap.
	if e.Mode != "coop_expedition" {
		for _, foe := range e.players {
			if foe.TeamID == p.TeamID || foe.State != "alive" {
				continue
			}
			obs, ok := e.perceivedHumans[foe.UserID]
			if !ok {
				obs = perceivedActor{X: foe.X, Y: foe.Y, Facing: foe.Facing}
			}
			fx, fy := int(math.Floor(obs.X)), int(math.Floor(obs.Y))
			dist := absInt(fx-gx) + absInt(fy-gy)
			if dist <= 2 {
				return true
			}
			// Classic player corner/choke trap: enemy has <= 2 exits nearby.
			if prof.chokeTrapEnabled && dist <= 3 && e.countOpenNeighbors(fx, fy) <= 2 && e.randFloat() < (0.60+0.35*p.BotTrapBias) {
				return true
			}
			// Line-of-sight cross trap or chain-seal follow-up.
			if (fx == gx && absInt(fy-gy) <= p.Power+1) || (fy == gy && absInt(fx-gx) <= p.Power+1) {
				if e.hasClearRay(gx, gy, fx, fy) {
					chance := 0.45 + 0.45*p.BotTrapBias
					if prof.chokeTrapEnabled && e.hasOwnBubbleNearby(p.UserID, gx, gy, p.Power+1) {
						chance += 0.20 // Follow-up second bubble to seal retreat lane.
					}
					if e.randFloat() < chance {
						return true
					}
				}
			}
		}
	} else {
		// Coop PVE: bomb near minions or along boss line.
		for _, m := range e.minions {
			if math.Hypot(m.X-(float64(gx)+0.5), m.Y-(float64(gy)+0.5)) <= float64(p.Power)+0.4 {
				mx, my := int(math.Floor(m.X)), int(math.Floor(m.Y))
				if mx == gx || my == gy || absInt(mx-gx)+absInt(my-gy) <= 2 {
					return true
				}
			}
		}
		if e.boss.Active && (e.boss.Phase == "active" || e.boss.Phase == "bump") {
			bx, by := int(math.Floor(e.boss.X)), int(math.Floor(e.boss.Y))
			if absInt(bx-gx) <= p.Power+1 && absInt(by-gy) <= 1 || absInt(by-gy) <= p.Power+1 && absInt(bx-gx) <= 1 {
				return true
			}
		}
	}
	return false
}

func (e *RoomEngine) countOpenNeighbors(gx, gy int) int {
	cnt := 0
	for _, d := range [4][2]int{{0, -1}, {0, 1}, {1, 0}, {-1, 0}} {
		nx, ny := gx+d[0], gy+d[1]
		if inBounds(nx, ny) && e.grid[ny][nx] == tileEmpty && !e.hasBubbleAt(nx, ny) {
			cnt++
		}
	}
	return cnt
}

func (e *RoomEngine) hasOwnBubbleNearby(userID string, gx, gy, radius int) bool {
	for _, b := range e.bubbles {
		if b.OwnerID == userID && absInt(b.GridX-gx)+absInt(b.GridY-gy) <= radius {
			return true
		}
	}
	return false
}

func (e *RoomEngine) tryBotModeSkillLocked(p *playerState, gx, gy int, field *[GridH][GridW]float64) bool {
	dirs := [4]string{"N", "S", "E", "W"}
	// Kick a nearby bubble straight toward an opponent or boss, ensuring it won't blast an ally.
	kickChance := 0.35 + 0.45*p.BotAggression
	maxKickFuse := 1.85 // Prefer snappy "late-fuse" kicks like real players.
	if e.Mode == "soccer_kick" {
		kickChance = 0.90
		maxKickFuse = 2.35
	}
	for _, d := range dirs {
		dx, dy := dirDelta(d)
		bx, by := gx+dx, gy+dy
		bub := e.findBubbleAt(bx, by)
		if bub == nil || bub.SlidingDir != "" || bub.FuseSec > maxKickFuse {
			continue
		}
		if e.lineHasHostileTargetLocked(p, bx, by, dx, dy) && e.kickIsSafeForAlliesLocked(p, bub, dx, dy) && e.randFloat() < kickChance {
			p.Facing = d
			if e.kickBubbleLocked(p) {
				if e.randFloat() < 0.25 {
					e.emitBotEmoteLocked(p, "smirk")
				}
				return true
			}
		}
	}

	// Push crate in box_push mode to crush an opponent or block an incoming pursuer.
	if e.Mode == "box_push" {
		for _, d := range dirs {
			dx, dy := dirDelta(d)
			tx, ty := gx+dx, gy+dy
			nx, ny := tx+dx, ty+dy
			if !inBounds(nx, ny) || e.grid[ty][tx] != tileCrate || e.grid[ny][nx] != tileEmpty || e.hasBubbleAt(nx, ny) {
				continue
			}
			for _, foe := range e.players {
				if foe.TeamID == p.TeamID || foe.State == "dead" {
					continue
				}
				fx, fy := int(math.Floor(foe.X)), int(math.Floor(foe.Y))
				// Direct crush on (nx, ny) or tactical lane block right in front of pursuer.
				if (fx == nx && fy == ny) || (absInt(fx-nx)+absInt(fy-ny) == 1 && e.randFloat() < 0.35) {
					p.Facing = d
					if e.pushBoxLocked(p) {
						return true
					}
				}
			}
		}
	}

	_ = field
	return false
}

func (e *RoomEngine) findBubbleAt(gx, gy int) *bubbleState {
	for _, b := range e.bubbles {
		if b.GridX == gx && b.GridY == gy {
			return b
		}
	}
	return nil
}

func (e *RoomEngine) kickIsSafeForAlliesLocked(p *playerState, bub *bubbleState, dx, dy int) bool {
	cx, cy := bub.GridX, bub.GridY
	maxSteps := int(math.Ceil(9.0 * bub.FuseSec))
	if maxSteps > GridW+GridH {
		maxSteps = GridW + GridH
	}
	for step := 1; step <= maxSteps; step++ {
		nx, ny := cx+dx, cy+dy
		if !inBounds(nx, ny) || e.grid[ny][nx] != tileEmpty || e.hasBubbleAt(nx, ny) {
			break
		}
		cx, cy = nx, ny
		// Reject kick if the sliding bubble is about to detonate right as it passes an ally.
		tArrive := float64(step) / 9.0
		if math.Abs(bub.FuseSec-tArrive) <= 0.45 {
			for _, ally := range e.players {
				if ally == p || ally.TeamID != p.TeamID || ally.State == "dead" {
					continue
				}
				ax, ay := int(math.Floor(ally.X)), int(math.Floor(ally.Y))
				if absInt(ax-cx)+absInt(ay-cy) <= bub.Power {
					return false
				}
			}
		}
	}
	for _, ally := range e.players {
		if ally == p || ally.TeamID != p.TeamID || ally.State == "dead" {
			continue
		}
		ax, ay := int(math.Floor(ally.X)), int(math.Floor(ally.Y))
		if (ax == cx && absInt(ay-cy) <= bub.Power && e.hasClearRay(cx, cy, ax, ay)) ||
			(ay == cy && absInt(ax-cx) <= bub.Power && e.hasClearRay(cx, cy, ax, ay)) ||
			(ax == cx && ay == cy) {
			return false
		}
	}
	return true
}

func (e *RoomEngine) lineHasHostileTargetLocked(p *playerState, sx, sy, dx, dy int) bool {
	for step := 1; step <= 6; step++ {
		tx, ty := sx+dx*step, sy+dy*step
		if !inBounds(tx, ty) || e.grid[ty][tx] != tileEmpty {
			return false
		}
		for _, foe := range e.players {
			if foe.TeamID != p.TeamID && foe.State != "dead" && int(math.Floor(foe.X)) == tx && int(math.Floor(foe.Y)) == ty {
				return true
			}
		}
		if e.boss.Active && absInt(int(math.Floor(e.boss.X))-tx) <= 1 && absInt(int(math.Floor(e.boss.Y))-ty) <= 1 {
			return true
		}
	}
	return false
}

func (e *RoomEngine) hasClearRay(x1, y1, x2, y2 int) bool {
	if x1 == x2 {
		step := 1
		if y2 < y1 {
			step = -1
		}
		for y := y1 + step; y != y2; y += step {
			if !inBounds(x1, y) || e.grid[y][x1] != tileEmpty {
				return false
			}
		}
		return true
	}
	if y1 == y2 {
		step := 1
		if x2 < x1 {
			step = -1
		}
		for x := x1 + step; x != x2; x += step {
			if !inBounds(x, y1) || e.grid[y1][x] != tileEmpty {
				return false
			}
		}
		return true
	}
	return false
}

func (e *RoomEngine) countAdjacentCrates(gx, gy int) int {
	cnt := 0
	for _, d := range [4][2]int{{0, -1}, {0, 1}, {1, 0}, {-1, 0}} {
		nx, ny := gx+d[0], gy+d[1]
		if inBounds(nx, ny) && e.grid[ny][nx] == tileCrate {
			cnt++
		}
	}
	return cnt
}

func (e *RoomEngine) hasPickupAt(gx, gy int) bool {
	for _, pk := range e.pickups {
		if pk.GridX == gx && pk.GridY == gy {
			return true
		}
	}
	return false
}

func (e *RoomEngine) humanNearbyNeedsPickup(bot *playerState, pk *pickupState) bool {
	for _, pl := range e.players {
		if pl.IsBot || pl.TeamID != bot.TeamID || pl.State != "alive" {
			continue
		}
		dHuman := math.Hypot(pl.X-(float64(pk.GridX)+0.5), pl.Y-(float64(pk.GridY)+0.5))
		dBot := math.Hypot(bot.X-(float64(pk.GridX)+0.5), bot.Y-(float64(pk.GridY)+0.5))
		if dHuman <= 2.6 && dHuman <= dBot+0.8 && pl.Pickups <= bot.Pickups {
			return true
		}
	}
	return false
}

func (e *RoomEngine) predictTile(p *playerState, steps int) (int, int) {
	gx, gy := int(math.Floor(p.X)), int(math.Floor(p.Y))
	dx, dy := dirDelta(p.Facing)
	for s := 0; s < steps; s++ {
		nx, ny := gx+dx, gy+dy
		if !inBounds(nx, ny) || e.grid[ny][nx] != tileEmpty {
			break
		}
		gx, gy = nx, ny
	}
	return gx, gy
}

func (e *RoomEngine) nearestReachableTo(bfs *bfsResult, tx, ty int) (int, int) {
	bestX, bestY := -1, -1
	bestScore := 1e9
	for y := 1; y < GridH-1; y++ {
		for x := 1; x < GridW-1; x++ {
			if bfs.dist[y][x] < 0 {
				continue
			}
			dTarget := absInt(x-tx) + absInt(y-ty)
			if dTarget > 4 {
				continue
			}
			sc := float64(dTarget)*3.0 + float64(bfs.dist[y][x])*0.4
			if sc < bestScore {
				bestScore = sc
				bestX, bestY = x, y
			}
		}
	}
	return bestX, bestY
}

// BuildTacticalDigest builds a compact match summary for the optional async free-LLM slow brain.
func (e *RoomEngine) BuildTacticalDigest() TacticalDigest {
	e.mu.Lock()
	defer e.mu.Unlock()

	crates := 0
	for y := 1; y < GridH-1; y++ {
		for x := 1; x < GridW-1; x++ {
			if e.grid[y][x] == tileCrate {
				crates++
			}
		}
	}

	style := e.classifyHumanStyleLocked()

	botSummary := make([]string, 0, 2)
	hasBots := false
	for _, p := range e.players {
		if p.IsBot && p.State != "dead" {
			hasBots = true
			botSummary = append(botSummary, fmt.Sprintf("%s(%s,spd=%.1f,bub=%d,pow=%d,intent=%s)",
				p.Nickname, p.BotPersona, p.Speed, p.MaxBubbles, p.Power, p.BotIntent))
		}
	}

	return TacticalDigest{
		guard:           e.captureGuardLocked(),
		RoomID:          e.RoomID,
		Mode:            e.Mode,
		BotDifficulty:   e.BotDifficulty,
		Chapter:         e.ExpeditionChapter,
		RemainingSec:    math.Round(e.RemainingSec*10) / 10,
		Wave:            e.Wave,
		Team1Score:      e.Team1Score,
		Team2Score:      e.Team2Score,
		BossActive:      e.boss.Active,
		BossHP:          e.boss.HP,
		BossMaxHP:       e.boss.MaxHP,
		MinionsAlive:    len(e.minions),
		CratesLeft:      crates,
		PickupsOnGround: len(e.pickups),
		HumanStyle:      style,
		BotSummary:      botSummary,
		HasBots:         hasBots,
	}
}

// ApplyTacticalDirective applies bounded strategic adjustments from the optional free-LLM slow brain.
// Strictly 0-P2W: only modifies tactical weights, boss pattern bias, and cosmetic emotes/callouts.
func (e *RoomEngine) ApplyTacticalDirective(dir TacticalDirective) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.applyTacticsLocked(e.captureGuardLocked(), dir)
}

func (e *RoomEngine) applyTacticsLocked(g tacticalGuard, dir TacticalDirective) bool {
	if e.Phase != "running" {
		return false
	}
	e.clearTacticsLocked()
	saved := &tacticalOverride{guard: g, bossTactic: e.boss.Tactic}
	applied := false
	clamp01 := func(v, fallback float64) float64 {
		if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
			return fallback
		}
		if v > 1.0 {
			return 1.0
		}
		if v < 0.15 {
			return 0.15
		}
		return v
	}

	for _, p := range e.players {
		if !p.IsBot || p.State == "dead" {
			continue
		}
		saved.bots = append(saved.bots, savedStrategy{p, p.BotPersona, p.BotAggression, p.BotFarmBias, p.BotTrapBias, p.BotRescueBias})
		applied = true
		switch dir.Persona {
		case personaRusher, personaFarmer, personaTrickster, personaPartner:
			if e.Mode != "coop_expedition" || dir.Persona == personaPartner {
				p.BotPersona = dir.Persona
			}
		}
		p.BotAggression = clamp01(dir.Aggression, p.BotAggression)
		p.BotFarmBias = clamp01(dir.FarmBias, p.BotFarmBias)
		p.BotTrapBias = clamp01(dir.TrapBias, p.BotTrapBias)
		p.BotRescueBias = clamp01(dir.RescueBias, p.BotRescueBias)

		if dir.Emote != "" && len(dir.Emote) <= 24 {
			e.emitBotEmoteLocked(p, dir.Emote)
		}
		if dir.Callout != "" {
			e.emitBotCalloutLocked(p, dir.Callout)
		}
	}

	if e.boss.Active {
		switch dir.BossTactic {
		case "balanced", "flank_pressure", "zone_control":
			e.boss.Tactic = dir.BossTactic
			applied = true
		}
	}
	if applied {
		e.tactical = saved
	}
	return applied
}
