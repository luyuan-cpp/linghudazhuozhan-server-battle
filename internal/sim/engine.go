package sim

import (
	"fmt"
	"math"
	"sort"
	"sync"

	"github.com/luyuan-cpp/linghudazhuozhan-server-battle/internal/protocol"
)

const (
	GridW          = 15
	GridH          = 13
	TickRateHz     = 20
	TickDt         = 1.0 / float64(TickRateHz)
	BaseSpeed      = 4.2
	MaxSpeed       = 6.4
	BaseBubbles    = 2
	MaxBubbles     = 6
	BasePower      = 2
	MaxPower       = 6
	MaxNeedles     = 3
	TrappedTTL     = 4.0
	FlameTTL       = 0.45
	InputBufferS   = 0.15
	CornerSlideTol = 0.44
)

type tileKind int

const (
	tileEmpty tileKind = iota
	tileWall
	tileCrate
)

type playerState struct {
	UserID            string
	Nickname          string
	HeroID            string
	BubbleSkinID      string
	OutfitID          string
	CompanionID       string
	CompanionStage    int
	MountSkinID       string
	MountVisualActive bool
	DyeID             string
	SwornPartnerID    string
	TeamID            int
	IsBot             bool
	Connected         bool
	X                 float64
	Y                 float64
	MoveDir           string
	Facing            string
	State             string // alive, trapped, dead
	ShieldUntil       int
	TrappedSec        float64
	RespawnSec        float64
	Speed             float64
	MaxBubbles        int
	Power             int
	Needles           int
	CarryingBun       bool
	Kills             int
	Rescues           int
	BondRescues       int
	CoopReviveUsed    bool
	Pickups           int
	BossDamage        int
	BunDelivered      int
	LastEmote         string
	LastSeq           int
	BufferedCmd       string
	BufferTTL         float64
	BotCooldown       float64
	BotPersona        string
	BotTargetX        int
	BotTargetY        int
	BotIntent         string
	BotCommitUntil    float64
	BotNeedleDelay    float64
	BotPauseSec       float64
	BotEmoteCD        float64
	BotOpenGreeted    bool
	BotAggression     float64
	BotFarmBias       float64
	BotTrapBias       float64
	BotRescueBias     float64
}

type bubbleState struct {
	ID         int
	OwnerID    string
	SkinID     string
	GridX      int
	GridY      int
	X          float64
	Y          float64
	Power      int
	FuseSec    float64
	SlidingDir string
	PassUsers  map[string]bool
}

type flameState struct {
	GridX   int
	GridY   int
	TTLSec  float64
	OwnerID string
}

type pickupState struct {
	ID    int
	GridX int
	GridY int
	Kind  string
}

type triggerState struct {
	ElementID int
	GridX     int
	GridY     int
	Frame     int
	MaxFrames int
	Active    bool
	Kind      string
}

type bunState struct {
	ID       int
	HomeX    int
	HomeY    int
	GridX    int
	GridY    int
	HolderID string
}

type bossState struct {
	Active          bool
	ID              string
	Name            string
	Phase           string // arrival, active, bump, defeat
	PhaseSec        float64
	X               float64
	Y               float64
	HP              int
	MaxHP           int
	AttackCD        float64
	PatrolDir       float64
	Enraged         bool
	TelegraphSec    float64
	PendingSkill    string
	SkillTargetX    int
	SkillTargetY    int
	SkillIndex      int
	StunImmunitySec float64
	HurtCooldownSec float64
	PostSkillPause  float64
	Tactic          string
}

type minionState struct {
	ID               int
	Kind             string
	Role             string
	HasSecondaryCoat bool
	X                float64
	Y                float64
	HP               int
	DirX             float64
	DirY             float64
	ThinkCD          float64
	HurtCooldownSec  float64
}

// RoomEngine is a self-contained deterministic 20Hz authoritative match simulation.
type RoomEngine struct {
	practice          *protocol.PracticeRules
	squad             bool
	powers            [3]teamPower
	mu                sync.Mutex
	RoomID            string
	Mode              string
	MapID             string
	Affix             string
	SecondaryAffix    string
	ExpeditionChapter string
	TeamResonanceSkin string
	GoldenDuelActive  bool
	PublicDuelTitle   string
	BotDifficulty     string
	FireworksCast     int
	PuzzleID          string
	PuzzleSpecRev     int
	IsAuthorVerify    bool
	WorkshopTileTheme string
	BubbleLimit       int
	BubblesRemaining  int
	SettlementURL     string

	Tick         int
	Phase        string
	WinnerTeam   int
	RemainingSec float64
	ElapsedSec   float64
	Wave         int
	Team1Score   int
	Team2Score   int

	grid               [GridH][GridW]tileKind
	players            []*playerState
	byUser             map[string]*playerState
	bubbles            []*bubbleState
	flames             []*flameState
	pickups            []*pickupState
	triggers           []*triggerState
	buns               []*bunState
	boss               bossState
	minions            []*minionState
	events             []protocol.BattleEvent
	nextID             int
	rng                uint64
	settled            bool
	humanCount         int
	perceivedHumans    map[string]perceivedActor
	perceiveCD         float64
	humanBubblesPlaced int
	humanTrappedCount  int
	humanCenterTicks   int
	humanEdgeTicks     int
	localAdaptCD       float64
	tactical           *tacticalOverride
	llmCalloutCD       float64
}

var spawnPoints = [4][2]int{
	{1, 1},
	{GridW - 2, GridH - 2},
	{GridW - 2, 1},
	{1, GridH - 2},
}

func NewRoomEngine(req protocol.CreateRoomReq) *RoomEngine {
	mode := normalizeMode(req.Mode)
	mapID := req.MapID
	if mapID == "" {
		mapID = "spring_town_01"
	}
	affix := normalizeAffix(req.Affix)
	secAffix := normalizeSecondaryAffix(req.SecondaryAffix, affix)
	chapter := req.ExpeditionChapter
	if mode == "coop_expedition" && chapter == "" {
		chapter = "ch1_dragon_lantern"
	}
	duration := 180.0
	if mode == "coop_expedition" {
		duration = 240.0
	} else if mode == "workshop_puzzle" {
		duration = 120.0
	}
	bubLimit := req.BubbleLimit
	if mode == "workshop_puzzle" && bubLimit <= 0 {
		bubLimit = 6
	}

	e := &RoomEngine{
		RoomID:            req.RoomID,
		Mode:              mode,
		MapID:             mapID,
		Affix:             affix,
		SecondaryAffix:    secAffix,
		ExpeditionChapter: chapter,
		TeamResonanceSkin: req.TeamResonanceSkin,
		GoldenDuelActive:  req.GoldenDuelActive,
		PublicDuelTitle:   req.PublicDuelTitle,
		BotDifficulty:     normalizeBotDifficulty(req.BotDifficulty),
		PuzzleID:          req.PuzzleID,
		PuzzleSpecRev:     req.PuzzleSpecRev,
		IsAuthorVerify:    req.IsAuthorVerify,
		WorkshopTileTheme: req.WorkshopTileTheme,
		BubbleLimit:       bubLimit,
		BubblesRemaining:  bubLimit,
		SettlementURL:     req.SettlementURL,
		Phase:             "running",
		RemainingSec:      duration,
		Wave:              1,
		byUser:            make(map[string]*playerState),
		nextID:            1,
		rng:               seedFromRoomID(req.RoomID),
	}
	if req.Practice != nil && ValidPractice(req) {
		rules := *req.Practice
		e.practice = &rules
		e.rng = seedFromRoomID("tactic:" + rules.Code)
		e.RemainingSec = float64(rules.Seconds)
	} else if mode == "workshop_puzzle" && req.PuzzleID != "" {
		e.rng = seedFromRoomID(fmt.Sprintf("puzzle:%s:%d", req.PuzzleID, req.PuzzleSpecRev))
	}
	e.initGrid(req.CustomCrates, req.CustomWalls)
	e.initPlayers(req.Players)
	e.initModeEntities()
	e.squad = e.isSquadLocked()
	return e
}

func normalizeMode(m string) string {
	switch m {
	case "classic_pvp", "bun_grab", "box_push", "soccer_kick", "coop_expedition", "workshop_puzzle":
		return m
	default:
		return "classic_pvp"
	}
}

func normalizeAffix(a string) string {
	switch a {
	case "standard", "speed_festival", "chain_fire", "treasure_drop":
		return a
	default:
		return "standard"
	}
}

func normalizeSecondaryAffix(a, primary string) string {
	switch a {
	case "speed_festival", "chain_fire", "treasure_drop":
		if a != primary {
			return a
		}
	}
	return ""
}

func (e *RoomEngine) hasAffix(name string) bool {
	return e.Affix == name || e.SecondaryAffix == name
}

func normalizeHero(h string) string {
	switch h {
	case "guan_yu", "lin_chong", "sun_wukong", "zhao_yun":
		return h
	default:
		return "guan_yu"
	}
}

func normalizeBotDifficulty(d string) string {
	switch d {
	case "casual", "normal", "master":
		return d
	default:
		return "normal"
	}
}

func seedFromRoomID(roomID string) uint64 {
	var h uint64 = 14695981039346656037
	for i := 0; i < len(roomID); i++ {
		h ^= uint64(roomID[i])
		h *= 1099511628211
	}
	if h == 0 {
		h = 0x9E3779B97F4A7C15
	}
	return h
}

func (e *RoomEngine) randFloat() float64 {
	e.rng ^= e.rng << 13
	e.rng ^= e.rng >> 7
	e.rng ^= e.rng << 17
	return float64(e.rng&0xFFFF) / 65536.0
}

func (e *RoomEngine) initGrid(customCrates, customWalls []protocol.GridCoord) {
	if e.Mode == "workshop_puzzle" {
		for y := 0; y < GridH; y++ {
			for x := 0; x < GridW; x++ {
				if x == 0 || y == 0 || x == GridW-1 || y == GridH-1 {
					e.grid[y][x] = tileWall
				} else {
					e.grid[y][x] = tileEmpty
				}
			}
		}
		for _, w := range customWalls {
			if w.X > 0 && w.X < GridW-1 && w.Y > 0 && w.Y < GridH-1 && !(w.X == 1 && w.Y == 1) {
				e.grid[w.Y][w.X] = tileWall
			}
		}
		placed := 0
		for _, c := range customCrates {
			if c.X > 0 && c.X < GridW-1 && c.Y > 0 && c.Y < GridH-1 && !(c.X == 1 && c.Y == 1) && e.grid[c.Y][c.X] == tileEmpty {
				e.grid[c.Y][c.X] = tileCrate
				placed++
			}
		}
		if placed == 0 {
			e.grid[1][3] = tileCrate
		}
		e.triggers = []*triggerState{
			{ElementID: 17021, GridX: 7, GridY: 3, MaxFrames: 4, Kind: "stone_gate"},
		}
		return
	}

	for y := 0; y < GridH; y++ {
		for x := 0; x < GridW; x++ {
			if x == 0 || y == 0 || x == GridW-1 || y == GridH-1 {
				e.grid[y][x] = tileWall
			} else if x%2 == 0 && y%2 == 0 {
				e.grid[y][x] = tileWall
			} else {
				e.grid[y][x] = tileEmpty
			}
		}
	}

	// Place destructible crates with strict 4-quadrant & 180-degree fairness across all 4 spawns.
	for y := 1; y <= GridH/2; y++ {
		for x := 1; x < GridW-1; x++ {
			if y == GridH/2 && x > GridW/2 {
				continue
			}
			mx, my := GridW-1-x, GridH-1-y
			if e.grid[y][x] != tileEmpty || e.grid[my][mx] != tileEmpty {
				continue
			}
			if isSpawnSafe(x, y) || isSpawnSafe(mx, my) {
				continue
			}
			// Keep center row/col slightly open in coop_expedition.
			if e.Mode == "coop_expedition" && (y == GridH/2 || x == GridW/2 || my == GridH/2 || mx == GridW/2) {
				continue
			}
			fx := min(x, mx)
			fy := min(y, my)
			crate := (fx+fy)%3 == 0 || (fx*3+fy*5)%7 == 0
			if e.practice != nil {
				// Mirror every seed across the midline, retaining clear exits.
				crate = (fx+fy+int(e.rng%3))%3 == 0 || (fx*3+fy*5+int(e.rng%7))%7 == 0
			}
			if crate {
				e.grid[y][x] = tileCrate
				e.grid[my][mx] = tileCrate
			}
		}
	}

	// Register the 4 d48dead2 interactive trigger elements across the arena.
	e.triggers = []*triggerState{
		{ElementID: 17021, GridX: 7, GridY: 3, MaxFrames: 4, Kind: "stone_gate"},
		{ElementID: 5021, GridX: 3, GridY: 6, MaxFrames: 4, Kind: "coral_pillar"},
		{ElementID: 5034, GridX: 11, GridY: 6, MaxFrames: 3, Kind: "festival_sailboat"},
		{ElementID: 19032, GridX: 7, GridY: 9, MaxFrames: 3, Kind: "jade_tent"},
	}
	for _, tr := range e.triggers {
		if e.grid[tr.GridY][tr.GridX] == tileCrate {
			e.grid[tr.GridY][tr.GridX] = tileEmpty
		}
	}
}

func isSpawnSafe(x, y int) bool {
	for _, sp := range spawnPoints {
		if absInt(x-sp[0])+absInt(y-sp[1]) <= 2 {
			return true
		}
	}
	return false
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func (e *RoomEngine) initPlayers(reqs []protocol.CreateRoomPlayer) {
	baseSpd := BaseSpeed
	basePow := BasePower
	baseNeedles := 1
	if e.hasAffix("speed_festival") {
		baseSpd = BaseSpeed * 1.2
	}
	if e.hasAffix("chain_fire") {
		basePow = BasePower + 1
	}
	if e.hasAffix("treasure_drop") {
		baseNeedles = 2
	}

	for i, rp := range reqs {
		if i >= 4 {
			break
		}
		sp := spawnPoints[i]
		if e.practice != nil {
			sp = spawnPoints[2*i]
		}
		team := rp.TeamID
		if e.Mode == "coop_expedition" || e.Mode == "workshop_puzzle" {
			team = 1
		} else if team != 1 && team != 2 {
			team = (i % 2) + 1
		}
		nick := rp.Nickname
		if nick == "" {
			nick = rp.UserID
		}
		compStage := rp.CompanionStage
		if rp.CompanionID != "" && compStage < 1 {
			compStage = 1
		}
		p := &playerState{
			UserID:         rp.UserID,
			Nickname:       nick,
			HeroID:         normalizeHero(rp.HeroID),
			BubbleSkinID:   rp.BubbleSkinID,
			OutfitID:       rp.OutfitID,
			CompanionID:    rp.CompanionID,
			CompanionStage: compStage,
			MountSkinID:    rp.MountSkinID,
			DyeID:          rp.DyeID,
			SwornPartnerID: rp.SwornPartnerID,
			TeamID:         team,
			IsBot:          false,
			Connected:      false,
			X:              float64(sp[0]) + 0.5,
			Y:              float64(sp[1]) + 0.5,
			Facing:         "S",
			State:          "alive",
			Speed:          baseSpd,
			MaxBubbles:     BaseBubbles,
			Power:          basePow,
			Needles:        baseNeedles,
		}
		e.players = append(e.players, p)
		e.byUser[p.UserID] = p
		e.humanCount++
	}

	// Ensure instant solo play:
	// - In non-coop modes with 1 team present, fill balanced human-like AI opponent(s).
	// - In solo coop_expedition (1 human), add 1 helpful "partner" AI teammate with identical 0-P2W base stats.
	heroes := []string{"guan_yu", "lin_chong", "sun_wukong", "zhao_yun"}
	if e.Mode == "coop_expedition" {
		if e.humanCount == 1 && len(e.players) < 4 {
			idx := len(e.players)
			sp := spawnPoints[idx]
			bot := &playerState{
				UserID:       fmt.Sprintf("bot_partner_%d", idx+1),
				Nickname:     e.pickBotNickname(idx),
				HeroID:       heroes[(idx+1)%len(heroes)],
				BubbleSkinID: e.pickBotCosmeticBubble(idx),
				TeamID:       1,
				IsBot:        true,
				Connected:    true,
				X:            float64(sp[0]) + 0.5,
				Y:            float64(sp[1]) + 0.5,
				Facing:       "N",
				State:        "alive",
				Speed:        baseSpd,
				MaxBubbles:   BaseBubbles,
				Power:        basePow,
				Needles:      baseNeedles,
			}
			e.initBotPersona(bot, personaPartner)
			e.players = append(e.players, bot)
			e.byUser[bot.UserID] = bot
		}
	} else if e.Mode != "workshop_puzzle" {
		hasT1, hasT2 := false, false
		for _, p := range e.players {
			if p.TeamID == 1 {
				hasT1 = true
			} else if p.TeamID == 2 {
				hasT2 = true
			}
		}
		opponents, persona := 1, ""
		if e.practice != nil {
			opponents, persona = e.humanCount, e.practice.Persona
		}
		for n := 0; !hasT2 && n < opponents && len(e.players) < 4; n++ {
			idx := len(e.players)
			sp := spawnPoints[idx]
			if e.practice != nil {
				sp = spawnPoints[2*n+1]
			}
			bot := &playerState{
				UserID:       fmt.Sprintf("bot_%d", idx+1),
				Nickname:     e.pickBotNickname(idx),
				HeroID:       heroes[idx%len(heroes)],
				BubbleSkinID: e.pickBotCosmeticBubble(idx),
				TeamID:       2,
				IsBot:        true,
				Connected:    true,
				X:            float64(sp[0]) + 0.5,
				Y:            float64(sp[1]) + 0.5,
				Facing:       "N",
				State:        "alive",
				Speed:        baseSpd,
				MaxBubbles:   BaseBubbles,
				Power:        basePow,
				Needles:      baseNeedles,
			}
			e.initBotPersona(bot, persona)
			e.players = append(e.players, bot)
			e.byUser[bot.UserID] = bot
		}
		if !hasT1 && len(e.players) < 4 {
			idx := len(e.players)
			sp := spawnPoints[idx]
			bot := &playerState{
				UserID:       fmt.Sprintf("bot_%d", idx+1),
				Nickname:     e.pickBotNickname(idx),
				HeroID:       heroes[idx%len(heroes)],
				BubbleSkinID: e.pickBotCosmeticBubble(idx),
				TeamID:       1,
				IsBot:        true,
				Connected:    true,
				X:            float64(sp[0]) + 0.5,
				Y:            float64(sp[1]) + 0.5,
				Facing:       "S",
				State:        "alive",
				Speed:        baseSpd,
				MaxBubbles:   BaseBubbles,
				Power:        basePow,
				Needles:      baseNeedles,
			}
			e.initBotPersona(bot, "")
			e.players = append(e.players, bot)
			e.byUser[bot.UserID] = bot
		}
	}
}

func (e *RoomEngine) initModeEntities() {
	switch e.Mode {
	case "bun_grab":
		e.grid[GridH/2][GridW/2] = tileEmpty
		e.buns = []*bunState{
			{ID: e.allocID(), HomeX: GridW / 2, HomeY: GridH / 2, GridX: GridW / 2, GridY: GridH / 2},
		}
	case "coop_expedition":
		e.spawnCoopWave(1)
	}
}

func (e *RoomEngine) spawnCoopWave(wave int) {
	e.Wave = wave
	scale := e.humanCount
	if scale < 1 {
		scale = 1
	}
	e.minions = nil
	switch wave {
	case 1:
		for i := 0; i < 1+scale; i++ {
			mx := 5 + (i*3)%(GridW-6)
			my := 3 + (i*2)%(GridH-6)
			e.grid[my][mx] = tileEmpty
			role := minionRoleChaser
			if i%2 == 1 {
				role = minionRoleFlanker
			}
			e.minions = append(e.minions, &minionState{
				ID:               e.allocID(),
				Kind:             "dew_jade_slime",
				Role:             role,
				HasSecondaryCoat: true, // Uses d48dead2 cladorn13301 secondary layer
				X:                float64(mx) + 0.5,
				Y:                float64(my) + 0.5,
				HP:               1,
				DirX:             1,
			})
		}
		e.pushEvent("wave_start", "system", "第1波：露玉水团出阵")
	case 2:
		roles := [3]string{minionRoleChaser, minionRoleFlanker, minionRoleHarasser}
		for i := 0; i < 2+scale; i++ {
			mx := 3 + (i*2)%(GridW-6)
			my := 5 + (i*3)%(GridH-7)
			e.grid[my][mx] = tileEmpty
			e.minions = append(e.minions, &minionState{
				ID:               e.allocID(),
				Kind:             "dew_jade_slime",
				Role:             roles[i%len(roles)],
				HasSecondaryCoat: true,
				X:                float64(mx) + 0.5,
				Y:                float64(my) + 0.5,
				HP:               2,
				DirY:             1,
			})
		}
		e.pushEvent("wave_start", "system", "第2波：露玉水团增援")
	default:
		hp := 4 + scale*2
		bossID, bossName := "dragon_lantern_beast", "盘龙铜灯兽"
		switch e.ExpeditionChapter {
		case "ch2_clockwork_kiln":
			bossID, bossName = "clockwork_kiln_lord", "机关炉魁"
		case "ch3_jade_bay_palace":
			bossID, bossName = "jade_bay_sovereign", "潮玉龙君"
		}
		e.grid[GridH/2][GridW/2] = tileEmpty
		e.boss = bossState{
			Active:    true,
			ID:        bossID,
			Name:      bossName,
			Phase:     "arrival",
			PhaseSec:  1.0,
			X:         float64(GridW/2) + 0.5,
			Y:         float64(GridH/2) + 0.5,
			HP:        hp,
			MaxHP:     hp,
			AttackCD:  2.2,
			PatrolDir: 1.0,
			Tactic:    "balanced",
		}
		e.pushEvent("boss_arrival", "boss", fmt.Sprintf("第3波首领：%s登场", bossName))
	}
}

func (e *RoomEngine) allocID() int {
	id := e.nextID
	e.nextID++
	return id
}

func (e *RoomEngine) pushEvent(kind, actorID, detail string) {
	e.events = append(e.events, protocol.BattleEvent{
		Tick:    e.Tick,
		Kind:    kind,
		ActorID: actorID,
		Detail:  detail,
	})
	if len(e.events) > 24 {
		e.events = e.events[len(e.events)-24:]
	}
}

func (e *RoomEngine) SetConnected(userID string, connected bool) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	p, ok := e.byUser[userID]
	if !ok {
		return false
	}
	p.Connected = connected
	if !connected {
		e.cancelCallLocked(p)
		p.MoveDir = ""
	}
	return true
}

func (e *RoomEngine) ApplyCommand(userID string, cmd protocol.ClientCommand) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.Phase != "running" {
		return false
	}
	p, ok := e.byUser[userID]
	if !ok {
		return false
	}
	if (cmd.Cmd == "rescue" || cmd.Cmd == "combo") && (!e.squad || cmd.Seq <= p.LastSeq || !p.Connected || p.State != "alive") {
		return false
	}
	if cmd.Seq > 0 && cmd.Seq < p.LastSeq {
		return false
	}
	if cmd.Seq > 0 {
		p.LastSeq = cmd.Seq
	}
	switch cmd.Cmd {
	case "rescue", "combo":
		return e.squadActionLocked(p, cmd.Cmd)
	case "move":
		if p.State == "alive" && isCardinal(cmd.Dir) {
			p.MoveDir = cmd.Dir
			p.Facing = cmd.Dir
		}
	case "stop":
		p.MoveDir = ""
	case "place_bubble":
		if p.State == "alive" {
			if e.placeBubbleLocked(p) {
				if !p.IsBot {
					e.humanBubblesPlaced++
				}
				p.BufferedCmd = ""
				p.BufferTTL = 0
			} else {
				p.BufferedCmd = "place_bubble"
				p.BufferTTL = InputBufferS
			}
		}
	case "use_needle":
		if p.State == "trapped" && p.Needles > 0 {
			p.Needles--
			p.State = "alive"
			p.TrappedSec = 0
			p.BufferedCmd = ""
			p.BufferTTL = 0
			e.pushEvent("needle_escape", p.UserID, "铜针自救脱困")
		} else if p.Needles > 0 {
			p.BufferedCmd = "use_needle"
			p.BufferTTL = InputBufferS
		}
	case "kick_bubble":
		if p.State == "alive" {
			if e.kickBubbleLocked(p) {
				p.BufferedCmd = ""
				p.BufferTTL = 0
			} else {
				p.BufferedCmd = "kick_bubble"
				p.BufferTTL = InputBufferS
			}
		}
	case "push_box":
		if p.State == "alive" {
			e.pushBoxLocked(p)
		}
	case "trigger_switch":
		if p.State == "alive" {
			e.activateNearestTriggerLocked(p)
		}
	case "emote":
		p.LastEmote = cmd.EmoteID
		e.pushEvent("emote", p.UserID, cmd.EmoteID)
	case "cast_firework":
		if e.FireworksCast < 5 {
			e.FireworksCast++
			e.pushEvent("celebration_firework", p.UserID, fmt.Sprintf("count=%d", e.FireworksCast))
		}
	case "coop_revive":
		// Strictly PVE-only, at most once per match (zero PVP P2W revive!).
		if e.Mode == "coop_expedition" && p.State == "dead" && !p.CoopReviveUsed {
			p.CoopReviveUsed = true
			p.State = "alive"
			p.TrappedSec = 0
			idx := 0
			for i, pl := range e.players {
				if pl == p {
					idx = i
					break
				}
			}
			sp := spawnPoints[idx%4]
			p.X = float64(sp[0]) + 0.5
			p.Y = float64(sp[1]) + 0.5
			e.pushEvent("coop_revive", p.UserID, "合作探险单局唯一自愿续命")
		}
	case "resign":
		e.cancelCallLocked(p)
		p.State = "dead"
		p.MoveDir = ""
		e.pushEvent("resign", p.UserID, "主动退场")
		e.checkWinLocked()
	}
	return true
}

func isCardinal(d string) bool {
	return d == "N" || d == "S" || d == "E" || d == "W"
}

func dirDelta(d string) (int, int) {
	switch d {
	case "N":
		return 0, -1
	case "S":
		return 0, 1
	case "E":
		return 1, 0
	case "W":
		return -1, 0
	default:
		return 0, 0
	}
}

func (e *RoomEngine) placeBubbleLocked(p *playerState) bool {
	gx, gy := int(math.Floor(p.X)), int(math.Floor(p.Y))
	if !inBounds(gx, gy) || e.grid[gy][gx] != tileEmpty {
		return false
	}
	owned := 0
	for _, b := range e.bubbles {
		if b.GridX == gx && b.GridY == gy {
			return false
		}
		if b.OwnerID == p.UserID {
			owned++
		}
	}
	if owned >= p.MaxBubbles {
		return false
	}
	if e.Mode == "workshop_puzzle" && e.BubbleLimit > 0 {
		if e.BubblesRemaining <= 0 {
			return false
		}
		e.BubblesRemaining--
	}
	fuse := 2.5
	if e.hasAffix("chain_fire") {
		fuse = 2.1
	}
	pass := make(map[string]bool)
	for _, other := range e.players {
		if other.State != "dead" && int(math.Floor(other.X)) == gx && int(math.Floor(other.Y)) == gy {
			pass[other.UserID] = true
		}
	}
	e.bubbles = append(e.bubbles, &bubbleState{
		ID:        e.allocID(),
		OwnerID:   p.UserID,
		SkinID:    p.BubbleSkinID,
		GridX:     gx,
		GridY:     gy,
		X:         float64(gx) + 0.5,
		Y:         float64(gy) + 0.5,
		Power:     p.Power,
		FuseSec:   fuse,
		PassUsers: pass,
	})
	e.pushEvent("bubble_place", p.UserID, fmt.Sprintf("%d,%d", gx, gy))
	return true
}

func (e *RoomEngine) kickBubbleLocked(p *playerState) bool {
	dx, dy := dirDelta(p.Facing)
	if dx == 0 && dy == 0 {
		return false
	}
	tx, ty := int(math.Floor(p.X))+dx, int(math.Floor(p.Y))+dy
	for _, b := range e.bubbles {
		if b.GridX == tx && b.GridY == ty && b.SlidingDir == "" {
			b.SlidingDir = p.Facing
			e.pushEvent("bubble_kick", p.UserID, p.Facing)
			return true
		}
	}
	return false
}

func (e *RoomEngine) pushBoxLocked(p *playerState) bool {
	dx, dy := dirDelta(p.Facing)
	if dx == 0 && dy == 0 {
		return false
	}
	tx, ty := int(math.Floor(p.X))+dx, int(math.Floor(p.Y))+dy
	nx, ny := tx+dx, ty+dy
	if !inBounds(tx, ty) || !inBounds(nx, ny) {
		return false
	}
	if e.grid[ty][tx] != tileCrate || e.grid[ny][nx] != tileEmpty {
		return false
	}
	if e.hasBubbleAt(nx, ny) {
		return false
	}
	e.grid[ty][tx] = tileEmpty
	e.grid[ny][nx] = tileCrate
	e.pushEvent("box_push", p.UserID, fmt.Sprintf("%d,%d->%d,%d", tx, ty, nx, ny))
	// Check if pushed box crushes a trapped opponent or damages boss/minion in box_push mode.
	for _, other := range e.players {
		if other.UserID != p.UserID && other.TeamID != p.TeamID && other.State != "dead" {
			if int(math.Floor(other.X)) == nx && int(math.Floor(other.Y)) == ny {
				other.State = "dead"
				p.Kills++
				e.pushEvent("box_crush", p.UserID, other.UserID)
			}
		}
	}
	return true
}

func (e *RoomEngine) activateNearestTriggerLocked(p *playerState) {
	px, py := int(math.Floor(p.X)), int(math.Floor(p.Y))
	for _, tr := range e.triggers {
		if absInt(tr.GridX-px)+absInt(tr.GridY-py) <= 2 {
			tr.Active = true
			tr.Frame = (tr.Frame + 1) % tr.MaxFrames
			e.pushEvent("map_trigger", p.UserID, fmt.Sprintf("%d:%d", tr.ElementID, tr.Frame))
			e.onTriggerActivatedForBossLocked(p.UserID, tr.ElementID)
			return
		}
	}
}

func (e *RoomEngine) hasBubbleAt(gx, gy int) bool {
	for _, b := range e.bubbles {
		if b.GridX == gx && b.GridY == gy {
			return true
		}
	}
	return false
}

func inBounds(x, y int) bool {
	return x >= 0 && x < GridW && y >= 0 && y < GridH
}

// Step advances the simulation by TickDt (50ms) and returns whether the match is finished.
func (e *RoomEngine) Step() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.Phase != "running" {
		return e.Phase == "finished"
	}
	e.Tick++
	e.ElapsedSec += TickDt
	e.RemainingSec -= TickDt
	if e.RemainingSec < 0 {
		e.RemainingSec = 0
	}

	e.expireTacticsLocked()
	e.stepBotsLocked()
	e.stepPlayersLocked()
	e.stepBubblesLocked()
	e.stepFlamesLocked()
	e.stepPickupsAndInteractionsLocked()
	e.consumeBufferedCommandsLocked()
	e.stepCoopLocked()
	e.checkWinLocked()
	return e.Phase == "finished"
}

func (e *RoomEngine) consumeBufferedCommandsLocked() {
	for _, p := range e.players {
		if p.BufferedCmd == "" || p.BufferTTL <= 0 {
			p.BufferedCmd = ""
			p.BufferTTL = 0
			continue
		}
		consumed := false
		switch p.BufferedCmd {
		case "place_bubble":
			if p.State == "alive" && e.placeBubbleLocked(p) {
				if !p.IsBot {
					e.humanBubblesPlaced++
				}
				consumed = true
			}
		case "use_needle":
			if p.State == "trapped" && p.Needles > 0 {
				p.Needles--
				p.State = "alive"
				p.TrappedSec = 0
				e.pushEvent("needle_escape", p.UserID, "铜针自救脱困")
				consumed = true
			}
		case "kick_bubble":
			if p.State == "alive" && e.kickBubbleLocked(p) {
				consumed = true
			}
		}
		if consumed {
			p.BufferedCmd = ""
			p.BufferTTL = 0
		} else {
			p.BufferTTL -= TickDt
			if p.BufferTTL <= 0 {
				p.BufferedCmd = ""
				p.BufferTTL = 0
			}
		}
	}
}

func (e *RoomEngine) isWalkableFor(p *playerState, gx, gy int) bool {
	if !inBounds(gx, gy) || e.grid[gy][gx] != tileEmpty {
		return false
	}
	for _, b := range e.bubbles {
		if b.GridX == gx && b.GridY == gy && !b.PassUsers[p.UserID] {
			return false
		}
	}
	return true
}

func (e *RoomEngine) stepPlayersLocked() {
	for _, p := range e.players {
		if p.State == "dead" {
			if e.Mode == "bun_grab" && p.RespawnSec > 0 {
				p.RespawnSec -= TickDt
				if p.RespawnSec <= 0 {
					idx := 0
					for i, pl := range e.players {
						if pl == p {
							idx = i
							break
						}
					}
					sp := spawnPoints[idx%4]
					p.X = float64(sp[0]) + 0.5
					p.Y = float64(sp[1]) + 0.5
					p.State = "alive"
					e.pushEvent("respawn", p.UserID, "重新登场")
				}
			}
			continue
		}
		if p.State == "trapped" {
			p.TrappedSec -= TickDt
			if p.TrappedSec <= 0 {
				p.State = "dead"
				e.dropBunIfHeldLocked(p)
				if e.Mode == "bun_grab" {
					p.RespawnSec = 3.0
				}
				e.pushEvent("eliminated", p.UserID, "水泡爆裂淘汰")
			}
			continue
		}
		if p.MoveDir == "" {
			continue
		}

		dx, dy := dirDelta(p.MoveDir)
		dist := p.Speed * TickDt
		nx := p.X + float64(dx)*dist
		ny := p.Y + float64(dy)*dist

		gx, gy := int(math.Floor(p.X)), int(math.Floor(p.Y))
		probeX := int(math.Floor(nx + float64(dx)*0.34))
		probeY := int(math.Floor(ny + float64(dy)*0.34))

		// Prevent stepping past an unwalkable intermediate tile at high speed.
		aheadBlocked := !e.isWalkableFor(p, probeX, probeY)
		if !aheadBlocked && (probeX != gx || probeY != gy) && !e.isWalkableFor(p, gx+dx, gy+dy) {
			aheadBlocked = true
		}

		// Bilateral corner-sliding: align smoothly toward open lane or slide past corner pillars.
		if dx != 0 {
			centerY := float64(gy) + 0.5
			if !aheadBlocked {
				if math.Abs(centerY-p.Y) <= 0.36 {
					ny = moveToward(p.Y, centerY, dist*0.85)
				}
			} else {
				fracY := p.Y - float64(gy)
				if fracY <= CornerSlideTol && e.isWalkableFor(p, gx, gy-1) && e.isWalkableFor(p, gx+dx, gy-1) {
					p.Y = moveToward(p.Y, float64(gy-1)+0.5, dist*0.95)
					continue
				} else if (1.0-fracY) <= CornerSlideTol && e.isWalkableFor(p, gx, gy+1) && e.isWalkableFor(p, gx+dx, gy+1) {
					p.Y = moveToward(p.Y, float64(gy+1)+0.5, dist*0.95)
					continue
				}
			}
		} else if dy != 0 {
			centerX := float64(gx) + 0.5
			if !aheadBlocked {
				if math.Abs(centerX-p.X) <= 0.36 {
					nx = moveToward(p.X, centerX, dist*0.85)
				}
			} else {
				fracX := p.X - float64(gx)
				if fracX <= CornerSlideTol && e.isWalkableFor(p, gx-1, gy) && e.isWalkableFor(p, gx-1, gy+dy) {
					p.X = moveToward(p.X, float64(gx-1)+0.5, dist*0.95)
					continue
				} else if (1.0-fracX) <= CornerSlideTol && e.isWalkableFor(p, gx+1, gy) && e.isWalkableFor(p, gx+1, gy+dy) {
					p.X = moveToward(p.X, float64(gx+1)+0.5, dist*0.95)
					continue
				}
			}
		}

		// Re-probe after lane-centering adjustment.
		probeX = int(math.Floor(nx + float64(dx)*0.34))
		probeY = int(math.Floor(ny + float64(dy)*0.34))
		if e.isWalkableFor(p, probeX, probeY) && ((probeX == gx && probeY == gy) || e.isWalkableFor(p, gx+dx, gy+dy)) {
			p.X = nx
			p.Y = ny
		} else {
			// Clamp forward edge cleanly without ever snapping backward if already past threshold.
			if dx > 0 {
				limit := float64(gx) + 0.66
				if p.X <= limit {
					p.X = math.Min(nx, limit)
				}
			} else if dx < 0 {
				limit := float64(gx) + 0.34
				if p.X >= limit {
					p.X = math.Max(nx, limit)
				}
			}
			if dy > 0 {
				limit := float64(gy) + 0.66
				if p.Y <= limit {
					p.Y = math.Min(ny, limit)
				}
			} else if dy < 0 {
				limit := float64(gy) + 0.34
				if p.Y >= limit {
					p.Y = math.Max(ny, limit)
				}
			}
		}

		// Clear pass-through permission once owner leaves bubble tile.
		pgx, pgy := int(math.Floor(p.X)), int(math.Floor(p.Y))
		for _, b := range e.bubbles {
			if b.PassUsers[p.UserID] && (b.GridX != pgx || b.GridY != pgy) {
				delete(b.PassUsers, p.UserID)
			}
		}
	}
}

func moveToward(cur, target, maxDelta float64) float64 {
	if math.Abs(target-cur) <= maxDelta {
		return target
	}
	if target > cur {
		return cur + maxDelta
	}
	return cur - maxDelta
}

func (e *RoomEngine) stepBubblesLocked() {
	var explode []*bubbleState
	for _, b := range e.bubbles {
		if b.SlidingDir != "" {
			dx, dy := dirDelta(b.SlidingDir)
			nx := b.X + float64(dx)*9.0*TickDt
			ny := b.Y + float64(dy)*9.0*TickDt
			ngx, ngy := int(math.Floor(nx)), int(math.Floor(ny))
			if !inBounds(ngx, ngy) || e.grid[ngy][ngx] != tileEmpty || ((ngx != b.GridX || ngy != b.GridY) && e.hasBubbleAt(ngx, ngy)) {
				b.SlidingDir = ""
				b.X = float64(b.GridX) + 0.5
				b.Y = float64(b.GridY) + 0.5
			} else {
				b.X = nx
				b.Y = ny
				b.GridX = ngx
				b.GridY = ngy
			}
		}
		b.FuseSec -= TickDt
		if b.FuseSec <= 0 {
			explode = append(explode, b)
		}
	}
	var brokenThisTick [GridH][GridW]bool
	for _, b := range explode {
		e.detonateBubbleLocked(b, &brokenThisTick)
	}
}

func (e *RoomEngine) detonateBubbleLocked(target *bubbleState, brokenThisTick *[GridH][GridW]bool) {
	// Ensure bubble is still active (guards recursive chain detonation).
	idx := -1
	for i, b := range e.bubbles {
		if b == target {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	e.bubbles = append(e.bubbles[:idx], e.bubbles[idx+1:]...)

	e.addFlameLocked(target.GridX, target.GridY, target.OwnerID)
	dirs := [4][2]int{{0, -1}, {0, 1}, {1, 0}, {-1, 0}}
	var chained []*bubbleState

	for _, d := range dirs {
		for step := 1; step <= target.Power; step++ {
			gx := target.GridX + d[0]*step
			gy := target.GridY + d[1]*step
			if !inBounds(gx, gy) || e.grid[gy][gx] == tileWall {
				break
			}
			e.addFlameLocked(gx, gy, target.OwnerID)
			if e.grid[gy][gx] == tileCrate {
				e.grid[gy][gx] = tileEmpty
				if brokenThisTick != nil {
					brokenThisTick[gy][gx] = true
				}
				e.maybeSpawnPickupLocked(gx, gy)
				break
			}
			if brokenThisTick != nil && brokenThisTick[gy][gx] {
				break
			}
			for _, other := range e.bubbles {
				if other.GridX == gx && other.GridY == gy {
					chained = append(chained, other)
				}
			}
		}
	}

	e.pushEvent("bubble_burst", target.OwnerID, fmt.Sprintf("%d,%d", target.GridX, target.GridY))
	for _, cb := range chained {
		e.detonateBubbleLocked(cb, brokenThisTick)
	}
}

func (e *RoomEngine) addFlameLocked(gx, gy int, ownerID string) {
	// Deduplicate overlapping flames in the same tick so snapshots stay lean and triggers advance once.
	for _, existing := range e.flames {
		if existing.GridX == gx && existing.GridY == gy && existing.TTLSec >= FlameTTL-TickDt*0.5 {
			existing.TTLSec = FlameTTL
			return
		}
	}
	e.flames = append(e.flames, &flameState{
		GridX:   gx,
		GridY:   gy,
		TTLSec:  FlameTTL,
		OwnerID: ownerID,
	})
	for _, tr := range e.triggers {
		if tr.GridX == gx && tr.GridY == gy {
			tr.Active = true
			tr.Frame = (tr.Frame + 1) % tr.MaxFrames
			if ownerID != "boss" {
				e.onTriggerActivatedForBossLocked(ownerID, tr.ElementID)
			}
		}
	}
}

func (e *RoomEngine) maybeSpawnPickupLocked(gx, gy int) {
	rate := 0.40
	if e.hasAffix("treasure_drop") {
		rate = 0.65
	}
	if e.randFloat() > rate {
		return
	}
	// Weighted drop table: keep needle rare (12%) while fueling core bubble/power/speed ramp.
	r := e.randFloat()
	kind := "capacity"
	switch {
	case r < 0.30:
		kind = "capacity"
	case r < 0.60:
		kind = "power"
	case r < 0.88:
		kind = "speed"
	default:
		kind = "needle"
	}
	e.pickups = append(e.pickups, &pickupState{
		ID:    e.allocID(),
		GridX: gx,
		GridY: gy,
		Kind:  kind,
	})
}

func (e *RoomEngine) stepFlamesLocked() {
	kept := e.flames[:0]
	for _, f := range e.flames {
		// Check player hits
		for _, p := range e.players {
			if p.State == "alive" && e.Tick > p.ShieldUntil && int(math.Floor(p.X)) == f.GridX && int(math.Floor(p.Y)) == f.GridY {
				e.cancelCallLocked(p)
				p.State = "trapped"
				p.TrappedSec = TrappedTTL
				p.MoveDir = ""
				if !p.IsBot {
					e.humanTrappedCount++
				}
				e.dropBunIfHeldLocked(p)
				e.pushEvent("player_trapped", p.UserID, f.OwnerID)
			}
		}
		// Check minion hits (boss's own lantern bubbles never hurt coop enemies)
		if f.OwnerID != "boss" {
			for i := len(e.minions) - 1; i >= 0; i-- {
				m := e.minions[i]
				if m.HurtCooldownSec <= 0 && int(math.Floor(m.X)) == f.GridX && int(math.Floor(m.Y)) == f.GridY {
					m.HP--
					m.HurtCooldownSec = FlameTTL + 0.05
					if owner, ok := e.byUser[f.OwnerID]; ok {
						owner.BossDamage += 10
					}
					if m.HP <= 0 {
						e.minions = append(e.minions[:i], e.minions[i+1:]...)
						e.pushEvent("minion_defeated", f.OwnerID, m.Kind)
					}
				}
			}
		}
		// Check boss hits (with brief i-frame so a single flame never ticks damage multiple times)
		if f.OwnerID != "boss" && e.boss.Active && e.boss.HurtCooldownSec <= 0 && (e.boss.Phase == "active" || e.boss.Phase == "bump") {
			if absInt(int(math.Floor(e.boss.X))-f.GridX) <= 1 && absInt(int(math.Floor(e.boss.Y))-f.GridY) <= 1 {
				e.boss.HP--
				e.boss.HurtCooldownSec = FlameTTL + 0.10
				e.boss.Phase = "bump"
				e.boss.PhaseSec = 0.45
				e.boss.TelegraphSec = 0
				e.boss.PendingSkill = ""
				if owner, ok := e.byUser[f.OwnerID]; ok {
					owner.BossDamage += 25
				}
				e.pushEvent("boss_hit", f.OwnerID, fmt.Sprintf("hp=%d", e.boss.HP))
				if e.boss.HP <= 0 {
					e.boss.HP = 0
					e.boss.Phase = "defeat"
					e.boss.PhaseSec = 0.8
					e.pushEvent("boss_defeat", f.OwnerID, fmt.Sprintf("%s退场", e.boss.Name))
				}
			}
		}
		f.TTLSec -= TickDt
		if f.TTLSec > 0 {
			kept = append(kept, f)
		}
	}
	e.flames = kept
}

func (e *RoomEngine) stepPickupsAndInteractionsLocked() {
	// Pickups
	for _, p := range e.players {
		if p.State != "alive" {
			continue
		}
		gx, gy := int(math.Floor(p.X)), int(math.Floor(p.Y))
		for i := len(e.pickups) - 1; i >= 0; i-- {
			pk := e.pickups[i]
			if pk.GridX == gx && pk.GridY == gy {
				switch pk.Kind {
				case "capacity":
					if p.MaxBubbles < MaxBubbles {
						p.MaxBubbles++
					}
				case "power":
					if p.Power < MaxPower {
						p.Power++
					}
				case "speed":
					p.Speed = math.Min(MaxSpeed, p.Speed+0.45)
					if p.MountSkinID != "" && !p.MountVisualActive {
						p.MountVisualActive = true
						e.pushEvent("mount_transform", p.UserID, p.MountSkinID)
					}
				case "needle":
					if p.Needles < MaxNeedles {
						p.Needles++
					}
				}
				p.Pickups++
				e.pickups = append(e.pickups[:i], e.pickups[i+1:]...)
				e.pushEvent("pickup", p.UserID, pk.Kind)
			}
		}
	}

	// Trapped player rescue (teammate touch) or pop (enemy touch)
	for _, a := range e.players {
		if a.State != "alive" {
			continue
		}
		for _, b := range e.players {
			if a == b || b.State != "trapped" {
				continue
			}
			if math.Hypot(a.X-b.X, a.Y-b.Y) <= 0.72 {
				if a.TeamID == b.TeamID {
					e.rescueLocked(a, b)
				} else {
					b.State = "dead"
					b.TrappedSec = 0
					a.Kills++
					if a.IsBot {
						e.emitBotEmoteLocked(a, "cheer")
					}
					if e.Mode == "bun_grab" {
						b.RespawnSec = 3.0
					}
					e.pushEvent("popped", a.UserID, b.UserID)
				}
			}
		}
	}

	// Bun grab carry & delivery
	if e.Mode == "bun_grab" {
		for _, bun := range e.buns {
			if bun.HolderID == "" {
				for _, p := range e.players {
					if p.State == "alive" && int(math.Floor(p.X)) == bun.GridX && int(math.Floor(p.Y)) == bun.GridY {
						bun.HolderID = p.UserID
						p.CarryingBun = true
						e.pushEvent("bun_pickup", p.UserID, "抱起灵包")
						break
					}
				}
			} else if holder, ok := e.byUser[bun.HolderID]; ok && holder.State == "alive" {
				bun.GridX = int(math.Floor(holder.X))
				bun.GridY = int(math.Floor(holder.Y))
				goalX, goalY := spawnPoints[0][0], spawnPoints[0][1]
				if holder.TeamID == 2 {
					goalX, goalY = spawnPoints[1][0], spawnPoints[1][1]
				}
				if absInt(bun.GridX-goalX)+absInt(bun.GridY-goalY) <= 1 {
					holder.CarryingBun = false
					holder.BunDelivered++
					if holder.TeamID == 1 {
						e.Team1Score++
					} else {
						e.Team2Score++
					}
					bun.HolderID = ""
					bun.GridX = bun.HomeX
					bun.GridY = bun.HomeY
					e.pushEvent("bun_delivery", holder.UserID, fmt.Sprintf("score=%d:%d", e.Team1Score, e.Team2Score))
				}
			}
		}
	}
}

func (e *RoomEngine) dropBunIfHeldLocked(p *playerState) {
	if !p.CarryingBun {
		return
	}
	p.CarryingBun = false
	for _, bun := range e.buns {
		if bun.HolderID == p.UserID {
			bun.HolderID = ""
		}
	}
}

func (e *RoomEngine) checkWinLocked() {
	if e.Phase != "running" {
		return
	}
	if e.Mode == "workshop_puzzle" {
		cratesLeft := 0
		for y := 1; y < GridH-1; y++ {
			for x := 1; x < GridW-1; x++ {
				if e.grid[y][x] == tileCrate {
					cratesLeft++
				}
			}
		}
		if cratesLeft == 0 {
			e.Phase = "finished"
			e.WinnerTeam = 1
			e.pushEvent("puzzle_cleared", "team1", "残局破阵成功")
			return
		}
		alive := 0
		for _, p := range e.players {
			if p.State != "dead" {
				alive++
			}
		}
		outOfBubbles := e.BubbleLimit > 0 && e.BubblesRemaining <= 0 && len(e.bubbles) == 0 && len(e.flames) == 0
		if alive == 0 || e.RemainingSec <= 0 || outOfBubbles {
			e.Phase = "finished"
			e.WinnerTeam = 0
			e.pushEvent("puzzle_failed", "system", "残局未能在限定水泡内破阵")
		}
		return
	}
	if e.Mode == "coop_expedition" {
		humanAlive := 0
		for _, p := range e.players {
			if !p.IsBot && p.State != "dead" {
				humanAlive++
			}
		}
		if humanAlive == 0 || e.RemainingSec <= 0 {
			e.Phase = "finished"
			e.WinnerTeam = 0
			e.pushEvent("coop_failed", "system", "探险撤退")
		}
		return
	}

	if e.Mode == "bun_grab" {
		if e.Team1Score >= 3 {
			e.Phase = "finished"
			e.WinnerTeam = 1
			return
		}
		if e.Team2Score >= 3 {
			e.Phase = "finished"
			e.WinnerTeam = 2
			return
		}
		if e.RemainingSec <= 0 {
			e.Phase = "finished"
			if e.Team1Score > e.Team2Score {
				e.WinnerTeam = 1
			} else if e.Team2Score > e.Team1Score {
				e.WinnerTeam = 2
			}
		}
		return
	}

	t1Alive, t2Alive := 0, 0
	for _, p := range e.players {
		if p.State != "dead" {
			if p.TeamID == 1 {
				t1Alive++
			} else {
				t2Alive++
			}
		}
	}
	if t1Alive == 0 && t2Alive == 0 {
		e.Phase = "finished"
		e.WinnerTeam = 0
	} else if t1Alive == 0 {
		e.Phase = "finished"
		e.WinnerTeam = 2
	} else if t2Alive == 0 {
		e.Phase = "finished"
		e.WinnerTeam = 1
	} else if e.RemainingSec <= 0 {
		e.Phase = "finished"
		if t1Alive > t2Alive {
			e.WinnerTeam = 1
		} else if t2Alive > t1Alive {
			e.WinnerTeam = 2
		}
	}
}

func (e *RoomEngine) Snapshot(msgType string) protocol.SnapshotEnvelope {
	return e.SnapshotWithOptions(msgType, true)
}

// SnapshotWithOptions omits static arena walls on periodic 10Hz ticks (except workshop_puzzle) to cut WS payload size ~45%.
func (e *RoomEngine) SnapshotWithOptions(msgType string, includeStaticWalls bool) protocol.SnapshotEnvelope {
	e.mu.Lock()
	defer e.mu.Unlock()
	if msgType == "" {
		msgType = "snapshot"
		if e.Phase == "finished" {
			msgType = "match_over"
		}
	}

	players := make([]protocol.PlayerSnapshot, 0, len(e.players))
	for _, p := range e.players {
		ready, used, ticks := e.powerStatusLocked(p)
		players = append(players, protocol.PlayerSnapshot{
			ComboReady:        ready,
			ComboUsed:         used,
			ComboTicks:        ticks,
			ShieldTicks:       max(0, p.ShieldUntil-e.Tick),
			UserID:            p.UserID,
			Nickname:          p.Nickname,
			HeroID:            p.HeroID,
			BubbleSkinID:      p.BubbleSkinID,
			OutfitID:          p.OutfitID,
			CompanionID:       p.CompanionID,
			CompanionStage:    p.CompanionStage,
			MountSkinID:       p.MountSkinID,
			MountVisualActive: p.MountVisualActive,
			DyeID:             p.DyeID,
			SwornPartnerID:    p.SwornPartnerID,
			TeamID:            p.TeamID,
			Persona:           p.BotPersona,
			IsBot:             p.IsBot,
			Connected:         p.Connected,
			X:                 math.Round(p.X*100) / 100,
			Y:                 math.Round(p.Y*100) / 100,
			Facing:            p.Facing,
			State:             p.State,
			TrappedSec:        math.Round(p.TrappedSec*100) / 100,
			Speed:             math.Round(p.Speed*100) / 100,
			MaxBubbles:        p.MaxBubbles,
			Power:             p.Power,
			Needles:           p.Needles,
			CarryingBun:       p.CarryingBun,
			Kills:             p.Kills,
			Rescues:           p.Rescues,
			BondRescues:       p.BondRescues,
			CoopReviveUsed:    p.CoopReviveUsed,
			Pickups:           p.Pickups,
			BossDamage:        p.BossDamage,
			BunDelivered:      p.BunDelivered,
			LastEmote:         p.LastEmote,
		})
	}
	bubbles := make([]protocol.BubbleSnapshot, 0, len(e.bubbles))
	for _, b := range e.bubbles {
		bubbles = append(bubbles, protocol.BubbleSnapshot{
			ID:         b.ID,
			OwnerID:    b.OwnerID,
			SkinID:     b.SkinID,
			GridX:      b.GridX,
			GridY:      b.GridY,
			X:          math.Round(b.X*100) / 100,
			Y:          math.Round(b.Y*100) / 100,
			Power:      b.Power,
			FuseSec:    math.Round(b.FuseSec*100) / 100,
			SlidingDir: b.SlidingDir,
		})
	}
	flames := make([]protocol.FlameSnapshot, 0, len(e.flames))
	for _, f := range e.flames {
		flames = append(flames, protocol.FlameSnapshot{
			GridX:  f.GridX,
			GridY:  f.GridY,
			TTLSec: math.Round(f.TTLSec*100) / 100,
		})
	}
	pickups := make([]protocol.PickupSnapshot, 0, len(e.pickups))
	for _, pk := range e.pickups {
		pickups = append(pickups, protocol.PickupSnapshot{
			ID:    pk.ID,
			GridX: pk.GridX,
			GridY: pk.GridY,
			Kind:  pk.Kind,
		})
	}
	var walls []protocol.GridCoord
	emitWalls := includeStaticWalls || e.Mode == "workshop_puzzle"
	if emitWalls {
		walls = make([]protocol.GridCoord, 0, 96)
	}
	crates := make([]protocol.CrateSnapshot, 0, 32)
	for y := 0; y < GridH; y++ {
		for x := 0; x < GridW; x++ {
			if e.grid[y][x] == tileWall {
				if emitWalls {
					walls = append(walls, protocol.GridCoord{X: x, Y: y})
				}
			} else if e.grid[y][x] == tileCrate {
				crates = append(crates, protocol.CrateSnapshot{
					GridX:    x,
					GridY:    y,
					Pushable: e.Mode == "box_push" || e.Mode == "workshop_puzzle",
				})
			}
		}
	}
	triggers := make([]protocol.TriggerSnapshot, 0, len(e.triggers))
	for _, tr := range e.triggers {
		triggers = append(triggers, protocol.TriggerSnapshot{
			ElementID: tr.ElementID,
			GridX:     tr.GridX,
			GridY:     tr.GridY,
			Frame:     tr.Frame,
			Active:    tr.Active,
			Kind:      tr.Kind,
		})
	}
	buns := make([]protocol.BunSnapshot, 0, len(e.buns))
	for _, bun := range e.buns {
		buns = append(buns, protocol.BunSnapshot{
			ID:       bun.ID,
			GridX:    bun.GridX,
			GridY:    bun.GridY,
			HolderID: bun.HolderID,
		})
	}
	minions := make([]protocol.MinionSnapshot, 0, len(e.minions))
	for _, m := range e.minions {
		minions = append(minions, protocol.MinionSnapshot{
			ID:               m.ID,
			Kind:             m.Kind,
			Role:             m.Role,
			HasSecondaryCoat: m.HasSecondaryCoat,
			X:                math.Round(m.X*100) / 100,
			Y:                math.Round(m.Y*100) / 100,
			HP:               m.HP,
		})
	}
	events := append([]protocol.BattleEvent(nil), e.events...)

	var code string
	if e.practice != nil {
		code = e.practice.Code
	}
	return protocol.SnapshotEnvelope{
		ChallengeCode:     code,
		Type:              msgType,
		Tick:              e.Tick,
		RoomID:            e.RoomID,
		Mode:              e.Mode,
		MapID:             e.MapID,
		Affix:             e.Affix,
		SecondaryAffix:    e.SecondaryAffix,
		ExpeditionChapter: e.ExpeditionChapter,
		TeamResonanceSkin: e.TeamResonanceSkin,
		GoldenDuelActive:  e.GoldenDuelActive,
		PublicDuelTitle:   e.PublicDuelTitle,
		BotDifficulty:     e.BotDifficulty,
		FireworksCast:     e.FireworksCast,
		PuzzleID:          e.PuzzleID,
		WorkshopTileTheme: e.WorkshopTileTheme,
		BubblesRemaining:  e.BubblesRemaining,
		GridWidth:         GridW,
		GridHeight:        GridH,
		Phase:             e.Phase,
		WinnerTeam:        e.WinnerTeam,
		RemainingSec:      math.Round(e.RemainingSec*10) / 10,
		Wave:              e.Wave,
		Team1Score:        e.Team1Score,
		Team2Score:        e.Team2Score,
		Players:           players,
		Bubbles:           bubbles,
		Flames:            flames,
		Pickups:           pickups,
		Walls:             walls,
		Crates:            crates,
		Triggers:          triggers,
		Buns:              buns,
		Boss: protocol.BossSnapshot{
			Active:       e.boss.Active,
			ID:           e.boss.ID,
			Name:         e.boss.Name,
			Phase:        e.boss.Phase,
			X:            math.Round(e.boss.X*100) / 100,
			Y:            math.Round(e.boss.Y*100) / 100,
			HP:           e.boss.HP,
			MaxHP:        e.boss.MaxHP,
			Enraged:      e.boss.Enraged,
			TelegraphSec: math.Round(e.boss.TelegraphSec*100) / 100,
			PendingSkill: e.boss.PendingSkill,
			SkillTargetX: e.boss.SkillTargetX,
			SkillTargetY: e.boss.SkillTargetY,
			Tactic:       e.boss.Tactic,
		},
		Minions: minions,
		Events:  events,
	}
}

// BuildSettlementOnce builds the authoritative match settlement payload at most once.
func (e *RoomEngine) BuildSettlementOnce() (protocol.SettlementPayload, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.Phase != "finished" || e.settled {
		return protocol.SettlementPayload{}, false
	}
	e.settled = true
	results := make([]protocol.PlayerSettlement, 0, len(e.players))
	for _, p := range e.players {
		if p.IsBot {
			continue
		}
		won := e.WinnerTeam != 0 && p.TeamID == e.WinnerTeam
		xp := 80 + p.Kills*25 + p.Rescues*20 + p.Pickups*5 + p.BunDelivered*35 + p.BossDamage
		if won {
			xp += 60
		}
		coins := 50 + p.Kills*15 + p.Rescues*15 + p.BunDelivered*20
		if won {
			coins += 40
		}
		results = append(results, protocol.PlayerSettlement{
			UserID:       p.UserID,
			TeamID:       p.TeamID,
			HeroID:       p.HeroID,
			CompanionID:  p.CompanionID,
			Won:          won,
			Kills:        p.Kills,
			Rescues:      p.Rescues,
			BondRescues:  p.BondRescues,
			Pickups:      p.Pickups,
			BossDamage:   p.BossDamage,
			BunDelivered: p.BunDelivered,
			PassXP:       xp,
			CoinsEarned:  coins,
		})
	}
	sort.Slice(results, func(i, j int) bool { return results[i].UserID < results[j].UserID })
	return protocol.SettlementPayload{
		RoomID:              e.RoomID,
		Mode:                e.Mode,
		MapID:               e.MapID,
		Affix:               e.Affix,
		ExpeditionChapter:   e.ExpeditionChapter,
		PuzzleID:            e.PuzzleID,
		PuzzleSpecRev:       e.PuzzleSpecRev,
		IsAuthorVerify:      e.IsAuthorVerify,
		WinnerTeam:          e.WinnerTeam,
		DurationSec:         int(math.Ceil(e.ElapsedSec)),
		TeamResonanceActive: e.TeamResonanceSkin != "",
		GoldenDuelActive:    e.GoldenDuelActive,
		FireworksCast:       e.FireworksCast,
		Players:             results,
	}, true
}
