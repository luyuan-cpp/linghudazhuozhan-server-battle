package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/luyuan-cpp/linghudazhuozhan-server-battle/internal/sim"
)

// LLMConfig configures the optional asynchronous "slow-brain" tactical director.
// The optional registry is evaluated only inside the asynchronous director worker.
type LLMConfig struct {
	Registry    string
	Endpoint    string
	Model       string
	APIKey      string
	Interval    time.Duration
	Timeout     time.Duration
	CircuitCool time.Duration
}

func LoadConfigFromEnv() LLMConfig {
	intervalSec := 8
	if raw := strings.TrimSpace(os.Getenv("LH_AI_LLM_INTERVAL_SEC")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil {
			intervalSec = v
		}
	}
	if intervalSec < 4 {
		intervalSec = 4
	} else if intervalSec > 60 {
		intervalSec = 60
	}

	timeoutMs := 2500
	if raw := strings.TrimSpace(os.Getenv("LH_AI_LLM_TIMEOUT_MS")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil {
			timeoutMs = v
		}
	}
	if timeoutMs < 500 {
		timeoutMs = 500
	} else if timeoutMs > 8000 {
		timeoutMs = 8000
	}

	return LLMConfig{
		Registry:    strings.TrimSpace(os.Getenv("LH_AI_LLM_REGISTRY")),
		Endpoint:    strings.TrimSpace(os.Getenv("LH_AI_LLM_ENDPOINT")),
		Model:       strings.TrimSpace(os.Getenv("LH_AI_LLM_MODEL")),
		APIKey:      strings.TrimSpace(os.Getenv("LH_AI_LLM_API_KEY")),
		Interval:    time.Duration(intervalSec) * time.Second,
		Timeout:     time.Duration(timeoutMs) * time.Millisecond,
		CircuitCool: 30 * time.Second,
	}
}

type Director struct {
	cfg    LLMConfig
	pool   providerPool
	client *http.Client

	mu           sync.Mutex
	failStreak   int
	circuitUntil time.Time
}

func NewDirector(cfg LLMConfig) *Director {
	if cfg.Interval <= 0 {
		cfg.Interval = 8 * time.Second
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 2500 * time.Millisecond
	}
	if cfg.CircuitCool <= 0 {
		cfg.CircuitCool = 30 * time.Second
	}
	return &Director{
		cfg: cfg,
		client: &http.Client{
			Timeout:       cfg.Timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func (d *Director) Enabled() bool {
	return d != nil && (d.cfg.Registry != "" || allowedDirect(d.cfg.Endpoint, d.cfg.Model))
}

func (d *Director) Model() string {
	if d == nil {
		return ""
	}
	if d.cfg.Registry != "" {
		return d.pool.model()
	}
	return d.cfg.Model
}

func (d *Director) Interval() time.Duration {
	if d == nil || d.cfg.Interval <= 0 {
		return 8 * time.Second
	}
	return d.cfg.Interval
}

func (d *Director) CircuitOpen(now time.Time) bool {
	if d == nil {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return now.Before(d.circuitUntil)
}

func (d *Director) recordResult(ok bool, now time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if ok {
		d.failStreak = 0
		d.circuitUntil = time.Time{}
		return
	}
	d.failStreak++
	if d.failStreak >= 3 {
		d.circuitUntil = now.Add(d.cfg.CircuitCool)
		d.failStreak = 0
	}
}

type chatReq struct {
	Model       string        `json:"model"`
	Temperature float64       `json:"temperature"`
	MaxTokens   int           `json:"max_tokens"`
	Messages    []chatMessage `json:"messages"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatResp struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

const tacticalSystemPrompt = `你是《灵葫大作战》（道家Q版春节泡泡竞技）的轻量战术导演。
根据战局JSON，输出且仅输出一行合法JSON来微调AI走位风格与表情互动（绝不修改任何数值属性）：
{"persona":"rusher|farmer|trickster|partner","aggression":0.15~1.0,"farm_bias":0.15~1.0,"trap_bias":0.15~1.0,"rescue_bias":0.15~1.0,"boss_tactic":"balanced|flank_pressure|zone_control","emote":"spring_greet|smirk|sweat|cheer|thanks","callout":"不超过14字的道家新春风格短句"}`

// Advise asynchronously queries the configured free LLM for a high-level tactical adjustment.
// Any network, rate-limit, timeout, or format error is safely isolated and never affects 20Hz simulation.
func (d *Director) Advise(ctx context.Context, digest sim.TacticalDigest) (sim.TacticalDirective, error) {
	if !d.Enabled() {
		return sim.TacticalDirective{}, errors.New("llm director disabled")
	}
	now := time.Now()
	if d.CircuitOpen(now) {
		return sim.TacticalDirective{}, errors.New("llm director circuit open")
	}

	digest.RoomID = "" // Room identifiers never leave the server.
	if d.cfg.Registry != "" {
		return d.adviseFromPool(ctx, digest)
	}
	dir, err := d.query(ctx, digest, d.cfg.Endpoint, d.cfg.Model, d.cfg.APIKey)
	d.recordResult(err == nil, time.Now())
	return dir, err
}

func (d *Director) query(ctx context.Context, digest sim.TacticalDigest, endpoint, model, key string) (sim.TacticalDirective, error) {
	digestRaw, err := json.Marshal(digest)
	if err != nil {
		return sim.TacticalDirective{}, err
	}

	reqBody, err := json.Marshal(chatReq{
		Model:       model,
		Temperature: 0.6,
		MaxTokens:   140,
		Messages: []chatMessage{
			{Role: "system", Content: tacticalSystemPrompt},
			{Role: "user", Content: string(digestRaw)},
		},
	})
	if err != nil {
		return sim.TacticalDirective{}, err
	}

	reqCtx, cancel := context.WithTimeout(ctx, d.cfg.Timeout)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(reqBody))
	if err != nil {
		return sim.TacticalDirective{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if key != "" {
		httpReq.Header.Set("Authorization", "Bearer "+key)
	}

	resp, err := d.client.Do(httpReq)
	if err != nil {
		return sim.TacticalDirective{}, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
	if err != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if err != nil {
			return sim.TacticalDirective{}, err
		}
		return sim.TacticalDirective{}, errors.New("llm upstream returned status " + strconv.Itoa(resp.StatusCode))
	}

	var parsed chatResp
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Choices) == 0 {
		return sim.TacticalDirective{}, errors.New("invalid llm chat response")
	}

	dir, err := ParseDirective(parsed.Choices[0].Message.Content)
	if err != nil {
		return sim.TacticalDirective{}, err
	}
	return dir, nil
}

// ParseDirective tolerantly extracts a TacticalDirective JSON object from raw LLM text
// (stripping optional <think>...</think> blocks or markdown ```json fences).
func ParseDirective(content string) (sim.TacticalDirective, error) {
	cleaned := strings.TrimSpace(content)
	for strings.Contains(cleaned, "<think>") {
		start := strings.Index(cleaned, "<think>")
		if end := strings.Index(cleaned[start:], "</think>"); end >= 0 {
			cleaned = strings.TrimSpace(cleaned[:start] + cleaned[start+end+len("</think>"):])
		} else {
			return sim.TacticalDirective{}, errors.New("unfinished reasoning block")
		}
	}
	cleaned = strings.TrimPrefix(cleaned, "```json")
	cleaned = strings.TrimPrefix(cleaned, "```")
	cleaned = strings.TrimSuffix(cleaned, "```")
	cleaned = strings.TrimSpace(cleaned)

	l := strings.IndexByte(cleaned, '{')
	r := strings.LastIndexByte(cleaned, '}')
	if l < 0 || r <= l {
		return sim.TacticalDirective{}, errors.New("no json object in llm response")
	}
	var dir sim.TacticalDirective
	if err := json.Unmarshal([]byte(cleaned[l:r+1]), &dir); err != nil {
		return sim.TacticalDirective{}, err
	}
	dir.Persona = strings.ToLower(strings.TrimSpace(dir.Persona))
	dir.BossTactic = strings.ToLower(strings.TrimSpace(dir.BossTactic))
	dir.Emote = strings.TrimSpace(dir.Emote)
	dir.Callout = strings.TrimSpace(dir.Callout)
	return dir, nil
}
