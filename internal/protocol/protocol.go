package protocol

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// All structs use flat JSON arrays compatible with Unity JsonUtility (no dynamic maps).

type GridCoord struct {
	X int `json:"x"`
	Y int `json:"y"`
}

type CreateRoomPlayer struct {
	UserID         string `json:"user_id"`
	Nickname       string `json:"nickname"`
	HeroID         string `json:"hero_id"`
	BubbleSkinID   string `json:"bubble_skin_id"`
	OutfitID       string `json:"outfit_id"`
	CompanionID    string `json:"companion_id"`
	CompanionStage int    `json:"companion_stage"`
	MountSkinID    string `json:"mount_skin_id"`
	DyeID          string `json:"dye_id"`
	SwornPartnerID string `json:"sworn_partner_id"`
	TeamID         int    `json:"team_id"`
}

// Practice rules come only from a signed lobby request. The code identifies
// immutable rules and seeds the board, independently of the private room ID.
type PracticeRules struct {
	Code    string `json:"code"`
	Persona string `json:"persona"`
	Seconds int    `json:"seconds"`
	Advisor bool   `json:"advisor"`
	Banter  bool   `json:"banter"`
}

type CreateRoomReq struct {
	Practice          *PracticeRules     `json:"practice,omitempty"`
	RoomID            string             `json:"room_id"`
	Mode              string             `json:"mode"`
	MapID             string             `json:"map_id"`
	Affix             string             `json:"affix"`
	SecondaryAffix    string             `json:"secondary_affix"`
	ExpeditionChapter string             `json:"expedition_chapter"`
	TeamResonanceSkin string             `json:"team_resonance_skin"`
	GoldenDuelActive  bool               `json:"golden_duel_active"`
	PublicDuelTitle   string             `json:"public_duel_title"`
	BotDifficulty     string             `json:"bot_difficulty"`
	PuzzleID          string             `json:"puzzle_id"`
	PuzzleSpecRev     int                `json:"puzzle_spec_rev"`
	IsAuthorVerify    bool               `json:"is_author_verify"`
	WorkshopTileTheme string             `json:"workshop_tile_theme"`
	BubbleLimit       int                `json:"bubble_limit"`
	CustomCrates      []GridCoord        `json:"custom_crates"`
	CustomWalls       []GridCoord        `json:"custom_walls"`
	SettlementURL     string             `json:"settlement_url"`
	Players           []CreateRoomPlayer `json:"players"`
}

type CreateRoomResp struct {
	OK      bool   `json:"ok"`
	RoomID  string `json:"room_id"`
	Mode    string `json:"mode"`
	MapID   string `json:"map_id"`
	Affix   string `json:"affix"`
	WSPath  string `json:"ws_path"`
	Message string `json:"message"`
}

type TicketClaims struct {
	RoomID       string `json:"room_id"`
	UserID       string `json:"user_id"`
	Nickname     string `json:"nickname"`
	HeroID       string `json:"hero_id"`
	BubbleSkinID string `json:"bubble_skin_id"`
	OutfitID     string `json:"outfit_id"`
	TeamID       int    `json:"team_id"`
	ExpUnix      int64  `json:"exp_unix"`
}

type ClientCommand struct {
	Cmd     string `json:"cmd"`
	Dir     string `json:"dir"`
	Seq     int    `json:"seq"`
	EmoteID string `json:"emote_id"`
}

type PlayerSnapshot struct {
	Persona           string  `json:"persona,omitempty"`
	UserID            string  `json:"user_id"`
	Nickname          string  `json:"nickname"`
	HeroID            string  `json:"hero_id"`
	BubbleSkinID      string  `json:"bubble_skin_id"`
	OutfitID          string  `json:"outfit_id"`
	CompanionID       string  `json:"companion_id"`
	CompanionStage    int     `json:"companion_stage"`
	MountSkinID       string  `json:"mount_skin_id"`
	MountVisualActive bool    `json:"mount_visual_active"`
	DyeID             string  `json:"dye_id"`
	SwornPartnerID    string  `json:"sworn_partner_id"`
	TeamID            int     `json:"team_id"`
	IsBot             bool    `json:"is_bot"`
	Connected         bool    `json:"connected"`
	X                 float64 `json:"x"`
	Y                 float64 `json:"y"`
	Facing            string  `json:"facing"`
	State             string  `json:"state"` // alive, trapped, dead
	ShieldTicks       int     `json:"shield_ticks,omitempty"`
	ComboTicks        int     `json:"combo_ticks,omitempty"`
	ComboReady        bool    `json:"combo_ready,omitempty"`
	ComboUsed         bool    `json:"combo_used,omitempty"`
	TrappedSec        float64 `json:"trapped_sec"`
	Speed             float64 `json:"speed"`
	MaxBubbles        int     `json:"max_bubbles"`
	Power             int     `json:"power"`
	Needles           int     `json:"needles"`
	CarryingBun       bool    `json:"carrying_bun"`
	Kills             int     `json:"kills"`
	Rescues           int     `json:"rescues"`
	BondRescues       int     `json:"bond_rescues"`
	CoopReviveUsed    bool    `json:"coop_revive_used"`
	Pickups           int     `json:"pickups"`
	BossDamage        int     `json:"boss_damage"`
	BunDelivered      int     `json:"bun_delivered"`
	LastEmote         string  `json:"last_emote"`
}

type BubbleSnapshot struct {
	ID         int     `json:"id"`
	OwnerID    string  `json:"owner_id"`
	SkinID     string  `json:"skin_id"`
	GridX      int     `json:"grid_x"`
	GridY      int     `json:"grid_y"`
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
	Power      int     `json:"power"`
	FuseSec    float64 `json:"fuse_sec"`
	SlidingDir string  `json:"sliding_dir"`
}

type FlameSnapshot struct {
	GridX  int     `json:"grid_x"`
	GridY  int     `json:"grid_y"`
	TTLSec float64 `json:"ttl_sec"`
}

type PickupSnapshot struct {
	ID    int    `json:"id"`
	GridX int    `json:"grid_x"`
	GridY int    `json:"grid_y"`
	Kind  string `json:"kind"` // capacity, power, speed, needle
}

type CrateSnapshot struct {
	GridX    int  `json:"grid_x"`
	GridY    int  `json:"grid_y"`
	Pushable bool `json:"pushable"`
}

type TriggerSnapshot struct {
	ElementID int    `json:"element_id"` // 17021, 5021, 5034, 19032 from d48dead2 delivery
	GridX     int    `json:"grid_x"`
	GridY     int    `json:"grid_y"`
	Frame     int    `json:"frame"`
	Active    bool   `json:"active"`
	Kind      string `json:"kind"`
}

type BunSnapshot struct {
	ID       int    `json:"id"`
	GridX    int    `json:"grid_x"`
	GridY    int    `json:"grid_y"`
	HolderID string `json:"holder_id"`
}

type BossSnapshot struct {
	Active       bool    `json:"active"`
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Phase        string  `json:"phase"` // arrival, active, bump, defeat
	X            float64 `json:"x"`
	Y            float64 `json:"y"`
	HP           int     `json:"hp"`
	MaxHP        int     `json:"max_hp"`
	Enraged      bool    `json:"enraged"`
	TelegraphSec float64 `json:"telegraph_sec"`
	PendingSkill string  `json:"pending_skill"`
	SkillTargetX int     `json:"skill_target_x"`
	SkillTargetY int     `json:"skill_target_y"`
	Tactic       string  `json:"tactic"`
}

type MinionSnapshot struct {
	ID               int     `json:"id"`
	Kind             string  `json:"kind"` // dew_jade_slime (with d48dead2 secondary layer)
	Role             string  `json:"role"` // chaser, flanker, harasser
	HasSecondaryCoat bool    `json:"has_secondary_coat"`
	X                float64 `json:"x"`
	Y                float64 `json:"y"`
	HP               int     `json:"hp"`
}

type BattleEvent struct {
	Tick    int    `json:"tick"`
	Kind    string `json:"kind"`
	ActorID string `json:"actor_id"`
	Detail  string `json:"detail"`
}

type SnapshotEnvelope struct {
	ChallengeCode     string            `json:"challenge_code,omitempty"`
	Type              string            `json:"type"` // snapshot, match_over, pong
	Tick              int               `json:"tick"`
	RoomID            string            `json:"room_id"`
	Mode              string            `json:"mode"`
	MapID             string            `json:"map_id"`
	Affix             string            `json:"affix"`
	SecondaryAffix    string            `json:"secondary_affix"`
	ExpeditionChapter string            `json:"expedition_chapter"`
	TeamResonanceSkin string            `json:"team_resonance_skin"`
	GoldenDuelActive  bool              `json:"golden_duel_active"`
	PublicDuelTitle   string            `json:"public_duel_title"`
	BotDifficulty     string            `json:"bot_difficulty"`
	FireworksCast     int               `json:"fireworks_cast"`
	PuzzleID          string            `json:"puzzle_id"`
	WorkshopTileTheme string            `json:"workshop_tile_theme"`
	BubblesRemaining  int               `json:"bubbles_remaining"`
	GridWidth         int               `json:"grid_width"`
	GridHeight        int               `json:"grid_height"`
	Phase             string            `json:"phase"` // running, finished
	WinnerTeam        int               `json:"winner_team"`
	RemainingSec      float64           `json:"remaining_sec"`
	Wave              int               `json:"wave"`
	Team1Score        int               `json:"team1_score"`
	Team2Score        int               `json:"team2_score"`
	Players           []PlayerSnapshot  `json:"players"`
	Bubbles           []BubbleSnapshot  `json:"bubbles"`
	Flames            []FlameSnapshot   `json:"flames"`
	Pickups           []PickupSnapshot  `json:"pickups"`
	Walls             []GridCoord       `json:"walls,omitempty"`
	Crates            []CrateSnapshot   `json:"crates"`
	Triggers          []TriggerSnapshot `json:"triggers"`
	Buns              []BunSnapshot     `json:"buns"`
	Boss              BossSnapshot      `json:"boss"`
	Minions           []MinionSnapshot  `json:"minions"`
	Events            []BattleEvent     `json:"events"`
}

type PlayerSettlement struct {
	UserID       string `json:"user_id"`
	TeamID       int    `json:"team_id"`
	HeroID       string `json:"hero_id"`
	CompanionID  string `json:"companion_id"`
	Won          bool   `json:"won"`
	Kills        int    `json:"kills"`
	Rescues      int    `json:"rescues"`
	BondRescues  int    `json:"bond_rescues"`
	Pickups      int    `json:"pickups"`
	BossDamage   int    `json:"boss_damage"`
	BunDelivered int    `json:"bun_delivered"`
	PassXP       int    `json:"pass_xp"`
	CoinsEarned  int    `json:"coins_earned"`
}

type SettlementPayload struct {
	RoomID              string             `json:"room_id"`
	Mode                string             `json:"mode"`
	MapID               string             `json:"map_id"`
	Affix               string             `json:"affix"`
	ExpeditionChapter   string             `json:"expedition_chapter"`
	PuzzleID            string             `json:"puzzle_id"`
	PuzzleSpecRev       int                `json:"puzzle_spec_rev"`
	IsAuthorVerify      bool               `json:"is_author_verify"`
	WinnerTeam          int                `json:"winner_team"`
	DurationSec         int                `json:"duration_sec"`
	TeamResonanceActive bool               `json:"team_resonance_active"`
	GoldenDuelActive    bool               `json:"golden_duel_active"`
	FireworksCast       int                `json:"fireworks_cast"`
	Players             []PlayerSettlement `json:"players"`
}

// SignBytes computes hex HMAC-SHA256 for internal HTTP requests and callbacks.
func SignBytes(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyBytes checks hex HMAC-SHA256 in constant time.
func VerifyBytes(secret string, body []byte, sigHex string) bool {
	if secret == "" || sigHex == "" {
		return false
	}
	expected := SignBytes(secret, body)
	return hmac.Equal([]byte(strings.ToLower(expected)), []byte(strings.ToLower(strings.TrimSpace(sigHex))))
}

// SignTicket creates a compact base64url(payload).sig ticket for WS auth & reconnect.
func SignTicket(secret string, claims TicketClaims) (string, error) {
	raw, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	b64 := base64.RawURLEncoding.EncodeToString(raw)
	sig := SignBytes(secret, []byte(b64))
	return b64 + "." + sig, nil
}

// VerifyTicket decodes and validates a signed WS join/reconnect ticket.
func VerifyTicket(secret, token string, now time.Time) (TicketClaims, error) {
	var claims TicketClaims
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return claims, errors.New("invalid ticket format")
	}
	if !VerifyBytes(secret, []byte(parts[0]), parts[1]) {
		return claims, errors.New("invalid ticket signature")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return claims, errors.New("invalid ticket encoding")
	}
	if err := json.Unmarshal(raw, &claims); err != nil {
		return claims, errors.New("invalid ticket payload")
	}
	if claims.ExpUnix > 0 && now.Unix() > claims.ExpUnix {
		return claims, errors.New("ticket expired")
	}
	if claims.RoomID == "" || claims.UserID == "" {
		return claims, errors.New("missing room_id or user_id")
	}
	return claims, nil
}
