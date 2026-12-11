package battle

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	errDirectorRateLimited = errors.New("llm director rpm limit reached")
	errDirectorCircuitOpen = errors.New("llm director circuit breaker open")
)

// LLMDirectorConfig configures an optional, pluggable OpenAI-compatible free LLM
// endpoint (e.g. local Ollama qwen2.5:3b / llama3.2:3b, or free-tier cloud APIs
// such as SiliconFlow / Groq / OpenRouter / Gemini OpenAI-compat).
// When EndpointURL is empty, the battle server runs 100% offline with Layer-1
// Utility AI + local Tactical Blackboard.
type LLMDirectorConfig struct {
	EndpointURL         string
	Model               string
	APIKey              string
	Scope               string // "boss_or_vow" (default, saves free RPM) | "all"
	MaxRPM              int    // process-wide sliding-window RPM cap (default 20)
	Timeout             time.Duration
	Cooldown            time.Duration
	CircuitOpenDuration time.Duration // backoff after 3 consecutive errors (default 30s)
}

type DirectorStats struct {
	Mode           string `json:"mode"`
	Scope          string `json:"scope"`
	MaxRPM         int    `json:"maxRpm"`
	Calls          int64  `json:"calls"`
	Applied        int64  `json:"applied"`
	DiscardedStale int64  `json:"discardedStale"`
	Fallbacks      int64  `json:"fallbacks"`
	RateLimited    int64  `json:"rateLimited"`
	CircuitOpen    bool   `json:"circuitOpen"`
}

// StrategicDirector produces macro-level tactical guidance asynchronously.
// Layer-1 Utility AI remains the sole millisecond-level executor so stale
// responses can never stall ticks or emit illegal actions.
type StrategicDirector interface {
	Mode() string
	CooldownMs() int64
	Timeout() time.Duration
	ShouldTrigger(hasBoss bool, vowMask int, endlessMode bool, wave int) bool
	RequestDirective(ctx context.Context, req DirectorContext) (TacticalDirective, error)
	RecordApplied()
	RecordDiscardedStale()
	Stats() DirectorStats
}

type DirectorHeroSummary struct {
	Role     string `json:"role"`
	Name     string `json:"name"`
	HPPct    int    `json:"hpPct"`
	Shield   int    `json:"shield"`
	Guarding bool   `json:"guarding,omitempty"`
	Reflect  bool   `json:"reflect,omitempty"`
	IsAI     bool   `json:"isAi,omitempty"`
	AIStance string `json:"aiStance,omitempty"`
}

type DirectorEnemySummary struct {
	Role     string `json:"role"`
	Name     string `json:"name"`
	HPPct    int    `json:"hpPct"`
	Shield   int    `json:"shield"`
	Charging bool   `json:"charging,omitempty"`
}

type DirectorContext struct {
	BattleID             string                 `json:"battleId"`
	Reason               string                 `json:"reason"`
	Wave                 int                    `json:"wave"`
	TargetWaves          int                    `json:"targetWaves"`
	RegionName           string                 `json:"regionName"`
	WeeklyAffix          string                 `json:"weeklyAffix"`
	TeamOrbEnergy        int                    `json:"teamOrbEnergy"`
	Resonance            int                    `json:"resonance"`
	PlayerShieldTurns    int                    `json:"playerShieldTurns"`
	PlayerHealTurns      int                    `json:"playerHealTurns"`
	PlayerGuardTurns     int                    `json:"playerGuardTurns"`
	PlayerBurstTurns     int                    `json:"playerBurstTurns"`
	BossInterruptedCount int                    `json:"bossInterruptedCount"`
	LastPlayerSignal     string                 `json:"lastPlayerSignal,omitempty"`
	Heroes               []DirectorHeroSummary  `json:"heroes"`
	Enemies              []DirectorEnemySummary `json:"enemies"`
}

type OpenAICompatDirector struct {
	cfg     LLMDirectorConfig
	httpCli *http.Client

	guardMu      sync.Mutex
	recentCalls  []time.Time
	consecErrors int
	circuitUntil time.Time

	calls          atomic.Int64
	applied        atomic.Int64
	discardedStale atomic.Int64
	fallbacks      atomic.Int64
	rateLimited    atomic.Int64
}

func NewOpenAICompatDirector(cfg LLMDirectorConfig) *OpenAICompatDirector {
	if strings.TrimSpace(cfg.EndpointURL) == "" {
		return nil
	}
	if strings.TrimSpace(cfg.Model) == "" {
		cfg.Model = "qwen2.5:3b"
	}
	if cfg.Scope != "all" {
		cfg.Scope = "boss_or_vow"
	}
	if cfg.MaxRPM <= 0 {
		cfg.MaxRPM = 20
	}
	if cfg.MaxRPM > 600 {
		cfg.MaxRPM = 600
	}
	if cfg.Timeout < 500*time.Millisecond {
		cfg.Timeout = 2500 * time.Millisecond
	}
	if cfg.Timeout > 6000*time.Millisecond {
		cfg.Timeout = 6000 * time.Millisecond
	}
	if cfg.Cooldown < 3000*time.Millisecond {
		cfg.Cooldown = DirectorDefaultCooldown * time.Millisecond
	}
	if cfg.Cooldown > 30000*time.Millisecond {
		cfg.Cooldown = 30000 * time.Millisecond
	}
	if cfg.CircuitOpenDuration <= 0 {
		cfg.CircuitOpenDuration = 30 * time.Second
	}
	return &OpenAICompatDirector{
		cfg: cfg,
		httpCli: &http.Client{
			Timeout: cfg.Timeout + 500*time.Millisecond,
		},
	}
}

func (d *OpenAICompatDirector) Mode() string {
	return "utility_plus_llm"
}

func (d *OpenAICompatDirector) CooldownMs() int64 {
	return d.cfg.Cooldown.Milliseconds()
}

func (d *OpenAICompatDirector) Timeout() time.Duration {
	return d.cfg.Timeout
}

func (d *OpenAICompatDirector) ShouldTrigger(hasBoss bool, vowMask int, endlessMode bool, wave int) bool {
	if d.cfg.Scope == "all" {
		return true
	}
	return hasBoss || vowMask > 0 || (endlessMode && wave >= 3)
}

func (d *OpenAICompatDirector) RecordApplied() {
	d.applied.Add(1)
}

func (d *OpenAICompatDirector) RecordDiscardedStale() {
	d.discardedStale.Add(1)
}

func (d *OpenAICompatDirector) Stats() DirectorStats {
	d.guardMu.Lock()
	circuitOpen := time.Now().Before(d.circuitUntil)
	d.guardMu.Unlock()
	return DirectorStats{
		Mode:           d.Mode(),
		Scope:          d.cfg.Scope,
		MaxRPM:         d.cfg.MaxRPM,
		Calls:          d.calls.Load(),
		Applied:        d.applied.Load(),
		DiscardedStale: d.discardedStale.Load(),
		Fallbacks:      d.fallbacks.Load(),
		RateLimited:    d.rateLimited.Load(),
		CircuitOpen:    circuitOpen,
	}
}

func (d *OpenAICompatDirector) allowRequest() error {
	now := time.Now()
	d.guardMu.Lock()
	defer d.guardMu.Unlock()

	if now.Before(d.circuitUntil) {
		d.rateLimited.Add(1)
		return errDirectorCircuitOpen
	}
	cutoff := now.Add(-time.Minute)
	kept := d.recentCalls[:0]
	for _, ts := range d.recentCalls {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	d.recentCalls = kept
	if len(d.recentCalls) >= d.cfg.MaxRPM {
		d.rateLimited.Add(1)
		return errDirectorRateLimited
	}
	d.recentCalls = append(d.recentCalls, now)
	return nil
}

func (d *OpenAICompatDirector) recordSuccess() {
	d.guardMu.Lock()
	d.consecErrors = 0
	d.circuitUntil = time.Time{}
	d.guardMu.Unlock()
}

func (d *OpenAICompatDirector) recordFailure() {
	d.fallbacks.Add(1)
	d.guardMu.Lock()
	d.consecErrors++
	if d.consecErrors >= 3 {
		d.circuitUntil = time.Now().Add(d.cfg.CircuitOpenDuration)
		d.consecErrors = 0
	}
	d.guardMu.Unlock()
}

type openAIChatRequest struct {
	Model       string              `json:"model"`
	Temperature float64             `json:"temperature"`
	MaxTokens   int                 `json:"max_tokens"`
	Messages    []openAIChatMessage `json:"messages"`
}

type openAIChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type openAIChatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

const directorSystemPrompt = `你是道家Q版多人回合制PvE游戏《葫里乾坤》的慢脑战术导演。
只输出严格单行JSON，禁止任何多余解释、禁止修改数值，字段如下：
{"enemyStrategy":"balanced|focus_healer|focus_squishy|break_shield|protect_boss","enemyTargetRole":"healer|dps|speed_support|tank|","enemyAggression":-0.35到0.35小数,"allyFocusMode":"balanced|burst_boss|clear_escorts|conserve_orbs|stabilize","allySaveOrbsForBreak":true或false,"bossCallout":"<=18字道家妖怪口吻喊话","allyCallout":"<=18字AI道友口吻喊话"}`

func (d *OpenAICompatDirector) RequestDirective(ctx context.Context, req DirectorContext) (TacticalDirective, error) {
	if err := d.allowRequest(); err != nil {
		return TacticalDirective{}, err
	}
	d.calls.Add(1)
	ctxJSON, err := json.Marshal(req)
	if err != nil {
		d.recordFailure()
		return TacticalDirective{}, err
	}
	payload := openAIChatRequest{
		Model:       d.cfg.Model,
		Temperature: 0.4,
		MaxTokens:   180,
		Messages: []openAIChatMessage{
			{Role: "system", Content: directorSystemPrompt},
			{Role: "user", Content: string(ctxJSON)},
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		d.recordFailure()
		return TacticalDirective{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, d.cfg.EndpointURL, bytes.NewReader(body))
	if err != nil {
		d.recordFailure()
		return TacticalDirective{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(d.cfg.APIKey) != "" {
		httpReq.Header.Set("Authorization", "Bearer "+strings.TrimSpace(d.cfg.APIKey))
	}
	resp, err := d.httpCli.Do(httpReq)
	if err != nil {
		d.recordFailure()
		return TacticalDirective{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		d.recordFailure()
		return TacticalDirective{}, fmt.Errorf("llm director http %d", resp.StatusCode)
	}
	rawBody, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		d.recordFailure()
		return TacticalDirective{}, err
	}
	var parsed openAIChatResponse
	if err := json.Unmarshal(rawBody, &parsed); err != nil {
		d.recordFailure()
		return TacticalDirective{}, err
	}
	if len(parsed.Choices) == 0 {
		d.recordFailure()
		return TacticalDirective{}, fmt.Errorf("llm director returned 0 choices")
	}
	dir, err := ParseLLMDirectiveContent(parsed.Choices[0].Message.Content, req.Wave)
	if err != nil {
		d.recordFailure()
		return TacticalDirective{}, err
	}
	d.recordSuccess()
	return dir, nil
}

// ParseLLMDirectiveContent extracts and strictly validates/clamps a macro
// TacticalDirective from model text (tolerating <think> tags & ```json fences
// common on free small local/cloud models).
func ParseLLMDirectiveContent(content string, wave int) (TacticalDirective, error) {
	cleaned := strings.TrimSpace(content)
	if idx := strings.Index(cleaned, "</think>"); idx >= 0 {
		cleaned = strings.TrimSpace(cleaned[idx+len("</think>"):])
	}
	cleaned = strings.TrimPrefix(cleaned, "```json")
	cleaned = strings.TrimPrefix(cleaned, "```")
	cleaned = strings.TrimSuffix(cleaned, "```")
	cleaned = strings.TrimSpace(cleaned)

	start := strings.Index(cleaned, "{")
	end := strings.LastIndex(cleaned, "}")
	if start < 0 || end <= start {
		return TacticalDirective{}, fmt.Errorf("no JSON object found in llm output")
	}
	jsonPart := cleaned[start : end+1]

	var dir TacticalDirective
	if err := json.Unmarshal([]byte(jsonPart), &dir); err != nil {
		return TacticalDirective{}, err
	}
	return normalizeDirective(dir, wave, "llm"), nil
}

func normalizeDirective(dir TacticalDirective, wave int, source string) TacticalDirective {
	switch dir.EnemyStrategy {
	case "balanced", "focus_healer", "focus_squishy", "break_shield", "protect_boss":
	default:
		dir.EnemyStrategy = "balanced"
	}
	switch dir.EnemyTargetRole {
	case "", "healer", "dps", "speed_support", "tank":
	default:
		dir.EnemyTargetRole = ""
	}
	if dir.EnemyAggression < -0.35 {
		dir.EnemyAggression = -0.35
	}
	if dir.EnemyAggression > 0.35 {
		dir.EnemyAggression = 0.35
	}
	switch dir.AllyFocusMode {
	case "balanced", "burst_boss", "clear_escorts", "conserve_orbs", "stabilize":
	default:
		dir.AllyFocusMode = "balanced"
	}
	dir.Wave = wave
	dir.Source = source
	dir.BossCallout = sanitizeCalloutText(dir.BossCallout)
	dir.AllyCallout = sanitizeCalloutText(dir.AllyCallout)
	dir.SummaryLabel = strategyDisplayLabel(dir.EnemyStrategy, dir.EnemyTargetRole)
	return dir
}

func (r *Room) SetStrategicDirector(director StrategicDirector) {
	r.mu.Lock()
	r.director = director
	r.mu.Unlock()
}

func (r *Room) buildDirectorContextLocked(reason string) DirectorContext {
	heroes := make([]DirectorHeroSummary, 0, len(r.Heroes))
	for _, h := range r.Heroes {
		if !h.Alive {
			continue
		}
		hpPct := 0
		if h.MaxHP > 0 {
			hpPct = h.HP * 100 / h.MaxHP
		}
		heroes = append(heroes, DirectorHeroSummary{
			Role:     h.Role,
			Name:     h.Name,
			HPPct:    hpPct,
			Shield:   h.Shield,
			Guarding: h.Guarding,
			Reflect:  h.ReflectTurns > 0,
			IsAI:     h.IsAI,
			AIStance: h.AIStance,
		})
	}
	enemies := make([]DirectorEnemySummary, 0, len(r.Enemies))
	for _, e := range r.Enemies {
		if !e.Alive {
			continue
		}
		hpPct := 0
		if e.MaxHP > 0 {
			hpPct = e.HP * 100 / e.MaxHP
		}
		enemies = append(enemies, DirectorEnemySummary{
			Role:     e.Role,
			Name:     e.Name,
			HPPct:    hpPct,
			Shield:   e.Shield,
			Charging: e.Charging,
		})
	}
	return DirectorContext{
		BattleID:             r.BattleID,
		Reason:               reason,
		Wave:                 r.Wave,
		TargetWaves:          r.TargetWaves,
		RegionName:           r.Region.Name,
		WeeklyAffix:          r.WeeklyAffix.Name,
		TeamOrbEnergy:        r.TeamOrbEnergy,
		Resonance:            r.Resonance,
		PlayerShieldTurns:    r.tactics.PlayerShieldTurns,
		PlayerHealTurns:      r.tactics.PlayerHealTurns,
		PlayerGuardTurns:     r.tactics.PlayerGuardTurns,
		PlayerBurstTurns:     r.tactics.PlayerBurstTurns,
		BossInterruptedCount: r.tactics.BossInterruptedCount,
		LastPlayerSignal:     r.tactics.LastPlayerSignal,
		Heroes:               heroes,
		Enemies:              enemies,
	}
}

// maybeTriggerAsyncDirectorLocked spawns a single non-blocking goroutine
// (equivalent to C++20 coroutine co_await) to ask the optional free LLM for a
// macro TacticalDirective. Never blocks Step() or holds Room.mu across I/O.
func (r *Room) maybeTriggerAsyncDirectorLocked(reason string) {
	// Hard fairness rule: Challenge Card speedrun rooms never invoke external LLM nondeterminism
	if r.director == nil || r.ChallengeCardID != "" || r.Phase == "finished" {
		return
	}
	if r.tactics.DirectorInFlight {
		return
	}
	hasBoss := false
	for _, e := range r.Enemies {
		if e.Alive && e.SpeciesID == "boss_001" {
			hasBoss = true
			break
		}
	}
	if !r.director.ShouldTrigger(hasBoss, r.VowMask, r.EndlessMode, r.Wave) {
		return
	}
	cooldownMs := r.director.CooldownMs()
	if cooldownMs <= 0 {
		cooldownMs = DirectorDefaultCooldown
	}
	sameWave := r.tactics.LastDirectorWave == r.Wave
	if sameWave && r.tactics.LastDirectorReqMs > 0 && r.ElapsedMs-r.tactics.LastDirectorReqMs < cooldownMs {
		return
	}

	r.tactics.DirectorInFlight = true
	r.tactics.LastDirectorReqMs = r.ElapsedMs
	r.tactics.LastDirectorWave = r.Wave
	reqWave := r.Wave
	dctx := r.buildDirectorContextLocked(reason)
	director := r.director
	parentCtx := r.ctx
	if parentCtx == nil {
		parentCtx = context.Background()
	}

	go func() {
		timeout := director.Timeout()
		if timeout <= 0 {
			timeout = 2500 * time.Millisecond
		}
		callCtx, cancel := context.WithTimeout(parentCtx, timeout)
		defer cancel()

		dir, err := director.RequestDirective(callCtx, dctx)
		if err != nil {
			r.mu.Lock()
			r.tactics.DirectorInFlight = false
			r.mu.Unlock()
			log.Printf("[ai-director] battle=%s wave=%d fallback to local utility AI: %v", dctx.BattleID, reqWave, err)
			return
		}
		applied, snap := r.applyAsyncDirective(reqWave, dir)
		if applied {
			if raw, mErr := json.Marshal(snap); mErr == nil {
				r.Broadcast(raw)
			}
		}
	}()
}

// applyAsyncDirective validates the wave epoch guard before committing an
// asynchronous directive. If the battle finished or moved to another wave while
// the LLM request was in flight, the stale directive is cleanly discarded.
func (r *Room) applyAsyncDirective(reqWave int, raw TacticalDirective) (bool, BattleSnapshot) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.tactics.DirectorInFlight = false
	if r.Phase == "finished" || r.Wave != reqWave {
		if r.director != nil {
			r.director.RecordDiscardedStale()
		}
		return false, BattleSnapshot{}
	}
	if r.director != nil {
		r.director.RecordApplied()
	}
	dir := normalizeDirective(raw, reqWave, "llm")
	dir.ExpiresAtMs = r.ElapsedMs + DirectiveTTLMs
	r.tactics.Directive = dir
	r.refreshEnemyIntentsLocked()

	if dir.BossCallout != "" {
		r.pushAICalloutLocked("enemy", "", dir.BossCallout)
	} else if dir.AllyCallout != "" {
		r.pushAICalloutLocked("ally", "", dir.AllyCallout)
	}
	return true, r.snapshotLocked()
}
