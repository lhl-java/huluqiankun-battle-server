package battle

import (
	"fmt"
	"hash/fnv"
	"math"
	"strings"
	"time"
)

const (
	MaxSpectatorsPerRoom    = 30
	SpectateCheerCooldownMs = 2000
)

// PuzzleConfig defines a fair, deterministic 1..6-turn Tactical Puzzle Workshop encounter
// (zero progression difference, zero resource/coin rewards, fail-closed turn limit).
type PuzzleConfig struct {
	PuzzleID       string `json:"puzzleId"`
	Title          string `json:"title"`
	SpecRevision   int    `json:"specRevision"`
	IsAuthorVerify bool   `json:"isAuthorVerify"`
	MaxHeroTurns   int    `json:"maxHeroTurns"`   // 1..6 hero turns
	HeroHPPercent  int    `json:"heroHpPercent"`  // 15..100
	StartingOrbs   int    `json:"startingOrbs"`   // 0..8
	EnemyKind      string `json:"enemyKind"`      // mob, boss
	EnemyCount     int    `json:"enemyCount"`     // 1..3
	EnemyHPPercent int    `json:"enemyHpPercent"` // 10..100
	EnemyShield    int    `json:"enemyShield"`    // 0..1200
	EnemyCharging  bool   `json:"enemyCharging"`
	BannedAction   string `json:"bannedAction"` // "", skill1, skill2, skill3
}

type spectatorRuntime struct {
	SessionID   uint64
	PlayerID    string
	Nickname    string
	LastCheerMs int64
}

var SpectateCheerLabels = map[string]string{
	"cheer_nice":    "漂亮！神来一笔！",
	"cheer_break":   "破盾打断太帅了！",
	"cheer_fortune": "招财进宝，必胜！",
}

func validateAndNormalizePuzzle(cfg *PuzzleConfig) (*PuzzleConfig, error) {
	if cfg == nil {
		return nil, nil
	}
	out := *cfg
	if strings.TrimSpace(out.PuzzleID) == "" {
		return nil, fmt.Errorf("puzzleId required")
	}
	if out.MaxHeroTurns < 1 || out.MaxHeroTurns > 6 {
		return nil, fmt.Errorf("puzzle maxHeroTurns must be 1..6")
	}
	if out.HeroHPPercent == 0 {
		out.HeroHPPercent = 100
	}
	if out.HeroHPPercent < 15 || out.HeroHPPercent > 100 {
		return nil, fmt.Errorf("puzzle heroHpPercent must be 15..100")
	}
	if out.StartingOrbs < 0 || out.StartingOrbs > MaxOrbEnergy {
		return nil, fmt.Errorf("puzzle startingOrbs must be 0..%d", MaxOrbEnergy)
	}
	if out.EnemyKind == "" {
		out.EnemyKind = "mob"
	}
	if out.EnemyKind != "mob" && out.EnemyKind != "boss" {
		return nil, fmt.Errorf("puzzle enemyKind must be mob or boss")
	}
	if out.EnemyCount == 0 {
		out.EnemyCount = 1
	}
	if out.EnemyCount < 1 || out.EnemyCount > 3 {
		return nil, fmt.Errorf("puzzle enemyCount must be 1..3")
	}
	if out.EnemyHPPercent == 0 {
		out.EnemyHPPercent = 40
	}
	if out.EnemyHPPercent < 10 || out.EnemyHPPercent > 100 {
		return nil, fmt.Errorf("puzzle enemyHpPercent must be 10..100")
	}
	if out.EnemyShield < 0 || out.EnemyShield > 1200 {
		return nil, fmt.Errorf("puzzle enemyShield must be 0..1200")
	}
	switch out.BannedAction {
	case "", "skill1", "skill2", "skill3":
	default:
		return nil, fmt.Errorf("invalid puzzle bannedAction %q", out.BannedAction)
	}
	if out.SpecRevision <= 0 {
		out.SpecRevision = 1
	}
	return &out, nil
}

func puzzleSeed(puzzleID string, rev int) int64 {
	h := fnv.New64a()
	_, _ = fmt.Fprintf(h, "%s:%d", puzzleID, rev)
	return int64(h.Sum64() & 0x7fffffffffffffff)
}

func (r *Room) spawnPuzzleWaveLocked() {
	p := r.Puzzle
	r.TeamOrbEnergy = p.StartingOrbs
	for _, h := range r.Heroes {
		if !h.Alive {
			continue
		}
		h.HP = int(math.Round(float64(h.MaxHP) * float64(p.HeroHPPercent) / 100.0))
		if h.HP < 1 {
			h.HP = 1
		}
		// Ensure hero acts promptly on turn 1 in deterministic puzzle setup
		h.ATB = ATBThreshold - 80
	}

	for i := 0; i < p.EnemyCount; i++ {
		pos := r.Region.EnemySlots[i%len(r.Region.EnemySlots)]
		if p.EnemyKind == "boss" {
			if p.EnemyCount == 1 {
				pos = r.Region.BossSlot
			}
			maxHP := 1800
			hp := int(math.Round(float64(maxHP) * float64(p.EnemyHPPercent) / 100.0))
			if hp < 1 {
				hp = 1
			}
			e := &actorRuntime{
				ActorSnapshot: ActorSnapshot{
					ActorID:     fmt.Sprintf("puz_boss_%d", i+1),
					Side:        "enemy",
					SpeciesID:   "boss_001",
					Name:        "残局·墨沼魁",
					Role:        "boss",
					DirectionID: "front_left_3_4",
					AnimAction:  "idle",
					SlotIndex:   i,
					PosX:        pos[0],
					PosY:        pos[1],
					HP:          hp,
					MaxHP:       maxHP,
					Shield:      p.EnemyShield,
					Alive:       true,
					Charging:    p.EnemyCharging,
				},
				ATK: 135,
				DEF: 60,
				SPD: 92,
			}
			if p.EnemyCharging {
				e.ChargeSkill = "墨海倾天"
				e.IntentTag = "蓄力大招·破盾可打断"
			}
			r.Enemies = append(r.Enemies, e)
		} else {
			maxHP := 720
			hp := int(math.Round(float64(maxHP) * float64(p.EnemyHPPercent) / 100.0))
			if hp < 1 {
				hp = 1
			}
			e := &actorRuntime{
				ActorSnapshot: ActorSnapshot{
					ActorID:     fmt.Sprintf("puz_mob_%d", i+1),
					Side:        "enemy",
					SpeciesID:   "mob_001",
					Name:        fmt.Sprintf("残局·苔团%d", i+1),
					Role:        "mob",
					DirectionID: "front_left_3_4",
					AnimAction:  "idle",
					SlotIndex:   i,
					PosX:        pos[0],
					PosY:        pos[1],
					HP:          hp,
					MaxHP:       maxHP,
					Shield:      p.EnemyShield,
					Alive:       true,
				},
				ATK: 88,
				DEF: 38,
				SPD: 86 + i*3,
			}
			r.Enemies = append(r.Enemies, e)
		}
	}
	r.pushEventLocked("sigil-strengthen", "system", "team", fmt.Sprintf("残局开盘 · 限 %d 步破阵", p.MaxHeroTurns), 0, false, false, false, 0.5, 0.5)
}

// ConnectSpectator registers a read-only spectator WS session without touching hero state.
func (r *Room) ConnectSpectator(playerID, nickname string, outCh chan []byte) (uint64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.spectators) >= MaxSpectatorsPerRoom {
		return 0, fmt.Errorf("spectator seat cap reached (%d)", MaxSpectatorsPerRoom)
	}
	r.nextSessionID++
	sid := r.nextSessionID
	if nickname == "" {
		nickname = "观战道友"
	}
	r.spectators[sid] = &spectatorRuntime{
		SessionID: sid,
		PlayerID:  playerID,
		Nickname:  nickname,
	}
	r.subscribers[sid] = outCh
	return sid, nil
}

// DisconnectSpectator removes a spectator WS session cleanly.
func (r *Room) DisconnectSpectator(sessionID uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.subscribers, sessionID)
	delete(r.spectators, sessionID)
}

// HandleSpectatorCommand enforces dual-lock spectate rules: spectators can NEVER send combat
// commands, and preset cheers only succeed when AllowSpectateChat was frozen true at room start.
func (r *Room) HandleSpectatorCommand(sessionID uint64, cmd ClientCommand) (BattleSnapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	spec, ok := r.spectators[sessionID]
	if !ok {
		return r.snapshotLocked(), fmt.Errorf("spectator session not found")
	}
	if cmd.Type != "spectate_cheer" {
		return r.snapshotLocked(), fmt.Errorf("spectators cannot issue combat command %q", cmd.Type)
	}
	if !r.AllowSpectateChat {
		return r.snapshotLocked(), fmt.Errorf("spectate chat disabled for this battle")
	}
	if r.Phase == "finished" {
		return r.snapshotLocked(), fmt.Errorf("battle already finished")
	}
	label, ok := SpectateCheerLabels[cmd.SignalCode]
	if !ok {
		return r.snapshotLocked(), fmt.Errorf("unknown spectate cheer %q", cmd.SignalCode)
	}
	nowMs := time.Now().UnixMilli()
	if nowMs-spec.LastCheerMs < SpectateCheerCooldownMs {
		return r.snapshotLocked(), fmt.Errorf("spectate cheer cooldown active")
	}
	spec.LastCheerMs = nowMs
	r.EventSeq++
	r.RecentSignals = append(r.RecentSignals, QuickSignalEvent{
		Seq:         r.EventSeq,
		PlayerID:    spec.PlayerID,
		Nickname:    "[观战]" + spec.Nickname,
		SignalCode:  cmd.SignalCode,
		Label:       label,
		TimestampMs: nowMs,
	})
	if len(r.RecentSignals) > MaxRecentSignals {
		r.RecentSignals = r.RecentSignals[len(r.RecentSignals)-MaxRecentSignals:]
	}
	return r.snapshotLocked(), nil
}
