package battle

import (
	"fmt"
	"math"
	"math/rand"
	"sync"
	"time"
)

const (
	MaxPlayersPerRoom    = 4
	ATBThreshold         = 1000
	MaxResonance         = 100
	MaxOrbEnergy         = 8
	StartingOrbEnergy    = 4
	MaxCurioRerolls      = 3
	MaxCurioSkips        = 2
	SignalCooldownMs     = 1500
	TurnTimeoutMs        = 15000
	CurioVoteTimeoutMs   = 15000
	MaxRecentEvents      = 12
	MaxRecentSignals     = 6
)

type CreateRoomRequest struct {
	RoomCode          string              `json:"roomCode"`
	RegionID          string              `json:"regionId"`
	DurationMinutes   int                 `json:"durationMinutes"` // 3, 6, or 12
	Affixes           []string            `json:"affixes"`
	SharedVisualTheme string              `json:"sharedVisualTheme"`
	SharedVisualOwner string              `json:"sharedVisualOwner"`
	Players           []RoomPlayerSeed    `json:"players"`
}

type RoomPlayerSeed struct {
	PlayerID       string `json:"playerId"`
	Nickname       string `json:"nickname"`
	SpiritID       string `json:"spiritId"`
	SpiritLevel    int    `json:"spiritLevel"`
	EquippedSkinID string `json:"equippedSkinId"`
	EmotePackID    string `json:"emotePackId"`
}

type ActorSnapshot struct {
	ActorID        string  `json:"actorId"`
	PlayerID       string  `json:"playerId"`
	Side           string  `json:"side"` // hero, enemy
	SpeciesID      string  `json:"speciesId"`
	Name           string  `json:"name"`
	Role           string  `json:"role"`
	DirectionID    string  `json:"directionId"`
	AnimAction     string  `json:"animAction"`
	EquippedSkinID string  `json:"equippedSkinId"`
	SlotIndex      int     `json:"slotIndex"`
	PosX           float64 `json:"posX"`
	PosY           float64 `json:"posY"`
	HP             int     `json:"hp"`
	MaxHP          int     `json:"maxHp"`
	Shield         int     `json:"shield"`
	ATB            int     `json:"atb"`
	Alive          bool    `json:"alive"`
	Connected      bool    `json:"connected"`
	Guarding       bool    `json:"guarding"`
	Stunned        bool    `json:"stunned"`
	DebuffTurns    int     `json:"debuffTurns"`
	DamageDealt    int     `json:"damageDealt"`
	HealingDone    int     `json:"healingDone"`
	ShieldGranted  int     `json:"shieldGranted"`
}

type FxEvent struct {
	Seq          int64   `json:"seq"`
	FxID         string  `json:"fxId"`
	SourceActor  string  `json:"sourceActor"`
	TargetActor  string  `json:"targetActor"`
	ActionName   string  `json:"actionName"`
	Amount       int     `json:"amount"`
	IsHeal       bool    `json:"isHeal"`
	IsShield     bool    `json:"isShield"`
	IsCrit       bool    `json:"isCrit"`
	PosX         float64 `json:"posX"`
	PosY         float64 `json:"posY"`
	TimestampMs  int64   `json:"timestampMs"`
}

type QuickSignalEvent struct {
	Seq         int64  `json:"seq"`
	PlayerID    string `json:"playerId"`
	Nickname    string `json:"nickname"`
	SignalCode  string `json:"signalCode"`
	Label       string `json:"label"`
	EmotePackID string `json:"emotePackId"`
	TimestampMs int64  `json:"timestampMs"`
}

type CurioVoteEntry struct {
	PlayerID string `json:"playerId"`
	CurioID  string `json:"curioId"`
}

type BattleSnapshot struct {
	Type              string             `json:"type"`
	BattleID          string             `json:"battleId"`
	RoomCode          string             `json:"roomCode"`
	RegionID          string             `json:"regionId"`
	RegionName        string             `json:"regionName"`
	PlateKey          string             `json:"plateKey"`
	Phase             string             `json:"phase"` // active, curio_vote, finished
	Result            string             `json:"result"` // "", victory, defeat, extracted
	Tick              int64              `json:"tick"`
	ElapsedMs         int64              `json:"elapsedMs"`
	DurationMinutes   int                `json:"durationMinutes"`
	Wave              int                `json:"wave"`
	TargetWaves       int                `json:"targetWaves"`
	EndlessMode       bool               `json:"endlessMode"`
	CanExtract        bool               `json:"canExtract"`
	ActiveActorID     string             `json:"activeActorId"`
	ActivePlayerID    string             `json:"activePlayerId"`
	TurnRemainingMs   int64              `json:"turnRemainingMs"`
	TeamOrbEnergy     int                `json:"teamOrbEnergy"`
	MaxOrbEnergy      int                `json:"maxOrbEnergy"`
	Resonance         int                `json:"resonance"`
	MaxResonance      int                `json:"maxResonance"`
	SynergyName       string             `json:"synergyName"`
	SynergyDesc       string             `json:"synergyDesc"`
	Affixes           []string           `json:"affixes"`
	SharedVisualTheme string             `json:"sharedVisualTheme"`
	SharedVisualOwner string             `json:"sharedVisualOwner"`
	VisualCombatBonus int                `json:"visualCombatBonus"` // Hard invariant: ALWAYS 0
	RerollsLeft       int                `json:"rerollsLeft"`
	SkipsLeft         int                `json:"skipsLeft"`
	BonusShards       int                `json:"bonusShards"`
	ActiveCurios      []CurioSpec        `json:"activeCurios"`
	CurioOptions      []CurioSpec        `json:"curioOptions"`
	CurioVotes        []CurioVoteEntry   `json:"curioVotes"`
	Actors            []ActorSnapshot    `json:"actors"`
	RecentEvents      []FxEvent          `json:"recentEvents"`
	RecentSignals     []QuickSignalEvent `json:"recentSignals"`
	MvpPlayerID       string             `json:"mvpPlayerId"`
}

type SettlementPlayer struct {
	PlayerID      string `json:"playerId"`
	SpiritID      string `json:"spiritId"`
	DamageDealt   int    `json:"damageDealt"`
	HealingDone   int    `json:"healingDone"`
	ShieldGranted int    `json:"shieldGranted"`
	Survived      bool   `json:"survived"`
}

type SettlementPayload struct {
	BattleID          string             `json:"battleId"`
	RoomCode          string             `json:"roomCode"`
	RegionID          string             `json:"regionId"`
	Result            string             `json:"result"`
	WavesCleared      int                `json:"wavesCleared"`
	DurationMs        int64              `json:"durationMs"`
	EndlessMode       bool               `json:"endlessMode"`
	BossDefeated      bool               `json:"bossDefeated"`
	NoDownClear       bool               `json:"noDownClear"`
	SharedVisualTheme string             `json:"sharedVisualTheme"`
	VisualCombatBonus int                `json:"visualCombatBonus"`
	MvpPlayerID       string             `json:"mvpPlayerId"`
	SpiritShards      int                `json:"spiritShards"`
	CosmeticCoins     int                `json:"cosmeticCoins"`
	PassXP            int                `json:"passXp"`
	Players           []SettlementPlayer `json:"players"`
}

type ClientCommand struct {
	Type        string `json:"type"` // action, resonance, curio_vote, curio_reroll, curio_skip, quick_signal, extract, ping
	Action      string `json:"action"` // basic, skill1, skill2, guard
	TargetID    string `json:"targetId"`
	CurioID     string `json:"curioId"`
	SignalCode  string `json:"signalCode"`
	ClientTime  int64  `json:"clientTime"`
}

type actorRuntime struct {
	ActorSnapshot
	ATK          int
	DEF          int
	SPD          int
	SessionID    uint64
	EmotePackID  string
	LastSignalMs int64
	EverDowned   bool
	TauntTurns   int
}

type Room struct {
	mu sync.Mutex

	BattleID          string
	RoomCode          string
	Region            RegionSpec
	DurationMinutes   int
	Affixes           []string
	SharedVisualTheme string
	SharedVisualOwner string

	Phase           string
	Result          string
	Tick            int64
	ElapsedMs       int64
	Wave            int
	TargetWaves     int
	EndlessMode     bool
	ActiveActorID   string
	TurnRemainingMs int64
	CurioTimerMs    int64

	TeamOrbEnergy   int
	Resonance       int
	SynergyName     string
	SynergyDesc     string
	SynergyResPct   int
	SynergyShield   int

	AtkBonusPct       int
	SpdBonusPct       int
	HealBonusPct      int
	ResonanceBonusPct int
	WaveShieldBonus   int
	ShardsBonusPct    int

	RerollsLeft  int
	SkipsLeft    int
	BonusShards  int
	ActiveCurios []CurioSpec
	CurioOptions []CurioSpec
	CurioVotes   map[string]string
	BossDefeated bool

	Heroes []*actorRuntime
	Enemies []*actorRuntime

	EventSeq      int64
	RecentEvents  []FxEvent
	RecentSignals []QuickSignalEvent

	rng           *rand.Rand
	nextSessionID uint64
	settled       bool
	onSettle      func(SettlementPayload)
	subscribers   map[uint64]chan []byte
}

func NewRoom(battleID string, req CreateRoomRequest, onSettle func(SettlementPayload)) (*Room, error) {
	if len(req.Players) == 0 || len(req.Players) > MaxPlayersPerRoom {
		return nil, fmt.Errorf("players count must be 1..%d, got %d", MaxPlayersPerRoom, len(req.Players))
	}
	duration := req.DurationMinutes
	if duration != 3 && duration != 6 && duration != 12 {
		duration = 6
	}
	region := FindRegion(req.RegionID)
	affixes := make([]string, 0, len(req.Affixes))
	for _, a := range req.Affixes {
		if a == "swift_tide" || a == "twin_boss" || a == "endless" {
			affixes = append(affixes, a)
		}
	}
	targetWaves := 3
	if duration == 3 {
		targetWaves = 2
	} else if duration == 12 {
		targetWaves = 4
	}
	endless := HasAffix(affixes, "endless")

	r := &Room{
		BattleID:          battleID,
		RoomCode:          req.RoomCode,
		Region:            region,
		DurationMinutes:   duration,
		Affixes:           affixes,
		SharedVisualTheme: req.SharedVisualTheme,
		SharedVisualOwner: req.SharedVisualOwner,
		Phase:             "active",
		Wave:              1,
		TargetWaves:       targetWaves,
		EndlessMode:       endless,
		TeamOrbEnergy:     StartingOrbEnergy,
		RerollsLeft:       MaxCurioRerolls,
		SkipsLeft:         MaxCurioSkips,
		ActiveCurios:      make([]CurioSpec, 0),
		CurioOptions:      make([]CurioSpec, 0),
		CurioVotes:        make(map[string]string),
		RecentEvents:      make([]FxEvent, 0, MaxRecentEvents),
		RecentSignals:     make([]QuickSignalEvent, 0, MaxRecentSignals),
		rng:               rand.New(rand.NewSource(time.Now().UnixNano())),
		onSettle:          onSettle,
		subscribers:       make(map[uint64]chan []byte),
	}

	distinctRoles := make(map[string]bool)
	for i, p := range req.Players {
		spec := FindSpirit(p.SpiritID)
		distinctRoles[spec.Role] = true
		level := p.SpiritLevel
		if level < 1 {
			level = 1
		}
		if level > 20 {
			level = 20
		}
		// Painless deterministic growth curve (never paywalled)
		lvlScale := 1.0 + float64(level-1)*0.04
		slot := region.HeroSlots[i%len(region.HeroSlots)]
		maxHP := int(math.Round(float64(spec.MaxHP) * lvlScale))
		hero := &actorRuntime{
			ActorSnapshot: ActorSnapshot{
				ActorID:        fmt.Sprintf("hero_%d", i+1),
				PlayerID:       p.PlayerID,
				Side:           "hero",
				SpeciesID:      spec.ID,
				Name:           p.Nickname,
				Role:           spec.Role,
				DirectionID:    "front_right_3_4",
				AnimAction:     "idle",
				EquippedSkinID: p.EquippedSkinID,
				SlotIndex:      i,
				PosX:           slot[0],
				PosY:           slot[1],
				HP:             maxHP,
				MaxHP:          maxHP,
				Alive:          true,
			},
			ATK:         int(math.Round(float64(spec.ATK) * lvlScale)),
			DEF:         int(math.Round(float64(spec.DEF) * lvlScale)),
			SPD:         spec.SPD,
			EmotePackID: p.EmotePackID,
		}
		if hero.Name == "" {
			hero.Name = spec.Name
		}
		r.Heroes = append(r.Heroes, hero)
	}

	if len(distinctRoles) >= 3 {
		r.SynergyName = "三清同心阵"
		r.SynergyDesc = "3+ 职能互补：乾坤共鸣充能 +15%，每波全队护盾 +120"
		r.SynergyResPct = 15
		r.SynergyShield = 120
	} else if len(distinctRoles) == 2 {
		r.SynergyName = "阴阳相济"
		r.SynergyDesc = "双职能协作：乾坤共鸣充能 +8%"
		r.SynergyResPct = 8
	}

	r.spawnWaveLocked(1)
	return r, nil
}

func (r *Room) spawnWaveLocked(wave int) {
	r.Wave = wave
	r.Enemies = r.Enemies[:0]
	r.ActiveActorID = ""
	r.TurnRemainingMs = 0

	// Apply wave shields from synergy + curios
	totalWaveShield := r.SynergyShield + r.WaveShieldBonus
	for _, h := range r.Heroes {
		if h.Alive {
			h.Guarding = false
			h.AnimAction = "idle"
			if totalWaveShield > 0 {
				h.Shield += totalWaveShield
			}
		}
	}

	playerScale := 0.55 + 0.45*float64(len(r.Heroes))
	waveScale := 1.0 + float64(wave-1)*0.20
	diff := r.Region.DifficultyMult * playerScale * waveScale

	isBossWave := wave >= r.TargetWaves && (wave == r.TargetWaves || wave%3 == 0)
	if isBossWave {
		bossCount := 1
		if HasAffix(r.Affixes, "twin_boss") {
			bossCount = 2
		}
		for i := 0; i < bossCount; i++ {
			pos := r.Region.BossSlot
			if bossCount == 2 {
				pos = r.Region.EnemySlots[i%len(r.Region.EnemySlots)]
			}
			hp := int(math.Round(2200 * diff))
			if bossCount == 2 {
				hp = int(math.Round(float64(hp) * 0.72))
			}
			r.Enemies = append(r.Enemies, &actorRuntime{
				ActorSnapshot: ActorSnapshot{
					ActorID:     fmt.Sprintf("boss_%d_%d", wave, i+1),
					Side:        "enemy",
					SpeciesID:   "boss_001",
					Name:        "墨沼魁",
					Role:        "boss",
					DirectionID: "front_left_3_4",
					AnimAction:  "idle",
					SlotIndex:   i,
					PosX:        pos[0],
					PosY:        pos[1],
					HP:          hp,
					MaxHP:       hp,
					Alive:       true,
				},
				ATK: int(math.Round(145 * r.Region.DifficultyMult * (1.0 + float64(wave-1)*0.10))),
				DEF: 76,
				SPD: 100,
			})
		}
		// One escort mob if single boss
		if bossCount == 1 {
			pos := r.Region.EnemySlots[0]
			hp := int(math.Round(650 * diff))
			r.Enemies = append(r.Enemies, &actorRuntime{
				ActorSnapshot: ActorSnapshot{
					ActorID:     fmt.Sprintf("mob_%d_escort", wave),
					Side:        "enemy",
					SpeciesID:   "mob_001",
					Name:        "苔团护卫",
					Role:        "mob",
					DirectionID: "front_left_3_4",
					AnimAction:  "idle",
					SlotIndex:   1,
					PosX:        pos[0],
					PosY:        pos[1],
					HP:          hp,
					MaxHP:       hp,
					Alive:       true,
				},
				ATK: int(math.Round(96 * r.Region.DifficultyMult)),
				DEF: 44,
				SPD: 92,
			})
		}
		return
	}

	mobCount := 2
	if len(r.Heroes) >= 3 || wave >= 2 {
		mobCount = 3
	}
	for i := 0; i < mobCount; i++ {
		pos := r.Region.EnemySlots[i%len(r.Region.EnemySlots)]
		hp := int(math.Round(680 * diff))
		r.Enemies = append(r.Enemies, &actorRuntime{
			ActorSnapshot: ActorSnapshot{
				ActorID:     fmt.Sprintf("mob_%d_%d", wave, i+1),
				Side:        "enemy",
				SpeciesID:   "mob_001",
				Name:        fmt.Sprintf("苔团%d号", i+1),
				Role:        "mob",
				DirectionID: "front_left_3_4",
				AnimAction:  "idle",
				SlotIndex:   i,
				PosX:        pos[0],
				PosY:        pos[1],
				HP:          hp,
				MaxHP:       hp,
				Alive:       true,
			},
			ATK: int(math.Round(94 * r.Region.DifficultyMult * (1.0 + float64(wave-1)*0.08))),
			DEF: 42,
			SPD: 90 + i*4,
		})
	}
}

// Connect registers a WebSocket session with a monotonic sessionID to prevent stale disconnect kicks.
func (r *Room) Connect(playerID string, outCh chan []byte) (uint64, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var found *actorRuntime
	for _, h := range r.Heroes {
		if h.PlayerID == playerID {
			found = h
			break
		}
	}
	if found == nil {
		return 0, false
	}
	r.nextSessionID++
	sid := r.nextSessionID
	if found.SessionID != 0 {
		delete(r.subscribers, found.SessionID)
	}
	found.SessionID = sid
	found.Connected = true
	r.subscribers[sid] = outCh
	return sid, true
}

// Disconnect only marks the player disconnected if sessionID still matches the active session.
func (r *Room) Disconnect(playerID string, sessionID uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.subscribers, sessionID)
	for _, h := range r.Heroes {
		if h.PlayerID == playerID && h.SessionID == sessionID {
			h.Connected = false
			break
		}
	}
}

func (r *Room) HasPlayer(playerID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, h := range r.Heroes {
		if h.PlayerID == playerID {
			return true
		}
	}
	return false
}

func (r *Room) IsFinished() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.Phase == "finished"
}

// Step advances authoritative battle simulation by dtMs milliseconds.
func (r *Room) Step(dtMs int64) (BattleSnapshot, *SettlementPayload) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.Phase == "finished" {
		return r.snapshotLocked(), nil
	}
	r.Tick++
	r.ElapsedMs += dtMs

	if r.Phase == "curio_vote" {
		r.CurioTimerMs -= dtMs
		if r.CurioTimerMs <= 0 {
			r.resolveCurioVoteLocked()
		}
		return r.snapshotLocked(), nil
	}

	// Active battle phase: if waiting for a hero turn, tick down turn timeout
	if r.ActiveActorID != "" {
		r.TurnRemainingMs -= dtMs
		if r.TurnRemainingMs <= 0 {
			if h := r.findHeroByActorLocked(r.ActiveActorID); h != nil {
				r.executeHeroActionLocked(h, "basic", "")
			} else {
				r.ActiveActorID = ""
			}
		}
		settlement := r.checkWaveAndOutcomeLocked()
		return r.snapshotLocked(), settlement
	}

	// Advance ATB gauges until next actor reaches ATBThreshold
	affixMult := 1.0
	if HasAffix(r.Affixes, "swift_tide") {
		affixMult = 1.2
	}
	dtSec := float64(dtMs) / 1000.0
	var ready *actorRuntime
	for _, h := range r.Heroes {
		if !h.Alive {
			continue
		}
		spd := float64(h.SPD) * (1.0 + float64(r.SpdBonusPct)/100.0) * affixMult
		h.ATB += int(math.Round(spd * 9.5 * dtSec))
		if h.ATB >= ATBThreshold && (ready == nil || h.ATB > ready.ATB) {
			ready = h
		}
	}
	for _, e := range r.Enemies {
		if !e.Alive {
			continue
		}
		spd := float64(e.SPD) * affixMult
		e.ATB += int(math.Round(spd * 8.5 * dtSec))
		if e.ATB >= ATBThreshold && (ready == nil || e.ATB > ready.ATB) {
			ready = e
		}
	}

	if ready != nil {
		ready.ATB -= ATBThreshold
		if ready.ATB < 0 {
			ready.ATB = 0
		}
		if ready.Stunned {
			ready.Stunned = false
			ready.AnimAction = "idle"
			r.pushEventLocked("control-lock", ready.ActorID, ready.ActorID, "玄墨禁锢解除", 0, false, false, false, ready.PosX, ready.PosY)
		} else if ready.Side == "hero" {
			ready.Guarding = false
			if r.TeamOrbEnergy < MaxOrbEnergy {
				r.TeamOrbEnergy++
			}
			r.ActiveActorID = ready.ActorID
			r.TurnRemainingMs = TurnTimeoutMs
			// If player is offline, auto-act after brief grace instead of stalling party
			if !ready.Connected && r.TurnRemainingMs > 2500 {
				r.TurnRemainingMs = 2500
			}
		} else {
			r.executeEnemyTurnLocked(ready)
		}
	}

	settlement := r.checkWaveAndOutcomeLocked()
	return r.snapshotLocked(), settlement
}

// HandleCommand processes an authenticated player command.
func (r *Room) HandleCommand(playerID string, cmd ClientCommand) (BattleSnapshot, *SettlementPayload, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	hero := r.findHeroByPlayerLocked(playerID)
	if hero == nil {
		return r.snapshotLocked(), nil, fmt.Errorf("player %s not in battle", playerID)
	}

	switch cmd.Type {
	case "action":
		if r.Phase != "active" {
			return r.snapshotLocked(), nil, fmt.Errorf("cannot act in phase %s", r.Phase)
		}
		if r.ActiveActorID != hero.ActorID {
			return r.snapshotLocked(), nil, fmt.Errorf("not %s's turn (active: %s)", hero.ActorID, r.ActiveActorID)
		}
		r.executeHeroActionLocked(hero, cmd.Action, cmd.TargetID)
		settlement := r.checkWaveAndOutcomeLocked()
		return r.snapshotLocked(), settlement, nil

	case "resonance":
		if r.Phase != "active" {
			return r.snapshotLocked(), nil, fmt.Errorf("cannot trigger resonance in phase %s", r.Phase)
		}
		if r.Resonance < MaxResonance {
			return r.snapshotLocked(), nil, fmt.Errorf("resonance not full (%d/%d)", r.Resonance, MaxResonance)
		}
		r.executeResonanceLocked(hero)
		settlement := r.checkWaveAndOutcomeLocked()
		return r.snapshotLocked(), settlement, nil

	case "curio_vote":
		if r.Phase != "curio_vote" {
			return r.snapshotLocked(), nil, fmt.Errorf("not in curio_vote phase")
		}
		valid := false
		for _, opt := range r.CurioOptions {
			if opt.ID == cmd.CurioID {
				valid = true
				break
			}
		}
		if !valid {
			return r.snapshotLocked(), nil, fmt.Errorf("unknown curio option %q", cmd.CurioID)
		}
		r.CurioVotes[playerID] = cmd.CurioID
		if r.allAliveHeroesVotedLocked() {
			r.resolveCurioVoteLocked()
		}
		return r.snapshotLocked(), nil, nil

	case "curio_reroll":
		if r.Phase != "curio_vote" {
			return r.snapshotLocked(), nil, fmt.Errorf("not in curio_vote phase")
		}
		if r.RerollsLeft <= 0 {
			return r.snapshotLocked(), nil, fmt.Errorf("no rerolls left")
		}
		r.RerollsLeft--
		r.CurioVotes = make(map[string]string)
		r.CurioOptions = r.rollCurioOptionsLocked()
		r.CurioTimerMs = CurioVoteTimeoutMs
		return r.snapshotLocked(), nil, nil

	case "curio_skip":
		if r.Phase != "curio_vote" {
			return r.snapshotLocked(), nil, fmt.Errorf("not in curio_vote phase")
		}
		if r.SkipsLeft <= 0 {
			return r.snapshotLocked(), nil, fmt.Errorf("no skips left")
		}
		r.SkipsLeft--
		r.BonusShards += 35
		r.CurioVotes = make(map[string]string)
		r.CurioOptions = r.CurioOptions[:0]
		r.Phase = "active"
		r.spawnWaveLocked(r.Wave + 1)
		return r.snapshotLocked(), nil, nil

	case "quick_signal":
		if r.ElapsedMs-hero.LastSignalMs < SignalCooldownMs && hero.LastSignalMs > 0 {
			return r.snapshotLocked(), nil, fmt.Errorf("quick signal cooldown active")
		}
		label := quickSignalLabel(cmd.SignalCode)
		if label == "" {
			return r.snapshotLocked(), nil, fmt.Errorf("unknown signalCode %q", cmd.SignalCode)
		}
		hero.LastSignalMs = r.ElapsedMs
		r.EventSeq++
		r.RecentSignals = append(r.RecentSignals, QuickSignalEvent{
			Seq:         r.EventSeq,
			PlayerID:    hero.PlayerID,
			Nickname:    hero.Name,
			SignalCode:  cmd.SignalCode,
			Label:       label,
			EmotePackID: hero.EmotePackID,
			TimestampMs: time.Now().UnixMilli(),
		})
		if len(r.RecentSignals) > MaxRecentSignals {
			r.RecentSignals = r.RecentSignals[len(r.RecentSignals)-MaxRecentSignals:]
		}
		return r.snapshotLocked(), nil, nil

	case "extract":
		if !r.EndlessMode || r.Wave < r.TargetWaves || r.Phase == "finished" {
			return r.snapshotLocked(), nil, fmt.Errorf("extract only allowed in endless mode after wave %d", r.TargetWaves)
		}
		settlement := r.finishLocked("extracted")
		return r.snapshotLocked(), settlement, nil

	default:
		return r.snapshotLocked(), nil, fmt.Errorf("unsupported command %q", cmd.Type)
	}
}

func quickSignalLabel(code string) string {
	switch code {
	case "focus_fire":
		return "[1] 集火目标"
	case "need_shield_heal":
		return "[2] 求盾求奶"
	case "trigger_resonance":
		return "[3] 开乾坤共鸣"
	case "hold_steady":
		return "[4] 道友稳住"
	default:
		return ""
	}
}

func (r *Room) executeHeroActionLocked(hero *actorRuntime, action string, targetID string) {
	spec := FindSpirit(hero.SpeciesID)
	r.ActiveActorID = ""
	r.TurnRemainingMs = 0

	atkMult := 1.0 + float64(r.AtkBonusPct)/100.0
	healMult := 1.0 + float64(r.HealBonusPct)/100.0
	if hero.DebuffTurns > 0 {
		atkMult *= 0.85
		hero.DebuffTurns--
	}

	switch action {
	case "guard":
		hero.Guarding = true
		hero.AnimAction = "guard"
		if !spec.HasGuardAction {
			hero.AnimAction = "cast"
		}
		sh := int(math.Round(float64(hero.DEF)*1.6 + 140))
		hero.Shield += sh
		hero.ShieldGranted += sh
		r.addResonanceLocked(16)
		r.pushEventLocked("jade-shield", hero.ActorID, hero.ActorID, "玄门守势", sh, false, true, false, hero.PosX, hero.PosY)

	case "skill1":
		if r.TeamOrbEnergy < spec.Skill1Cost {
			r.executeHeroBasicLocked(hero, spec, targetID, atkMult)
			return
		}
		r.TeamOrbEnergy -= spec.Skill1Cost
		hero.AnimAction = "cast"
		r.addResonanceLocked(22)
		switch spec.ID {
		case "char_002": // 桃枝 AOE
			for _, e := range r.Enemies {
				if e.Alive {
					dmg := r.applyDamageLocked(hero, e, float64(hero.ATK)*1.25*atkMult)
					r.pushEventLocked(spec.Skill1Fx, hero.ActorID, e.ActorID, spec.Skill1Name, dmg, false, false, false, e.PosX, e.PosY)
				}
			}
		case "char_003": // 砚山 taunt + damage
			hero.TauntTurns = 2
			target := r.pickEnemyLocked(targetID)
			if target != nil {
				dmg := r.applyDamageLocked(hero, target, float64(hero.ATK)*1.45*atkMult)
				r.pushEventLocked(spec.Skill1Fx, hero.ActorID, target.ActorID, spec.Skill1Name, dmg, false, false, false, target.PosX, target.PosY)
			}
		case "char_004": // 铃溪 team heal
			for _, ally := range r.Heroes {
				if ally.Alive {
					heal := int(math.Round(float64(ally.MaxHP)*0.24*healMult + 120))
					ally.HP += heal
					if ally.HP > ally.MaxHP {
						ally.HP = ally.MaxHP
					}
					hero.HealingDone += heal
					r.pushEventLocked(spec.Skill1Fx, hero.ActorID, ally.ActorID, spec.Skill1Name, heal, true, false, false, ally.PosX, ally.PosY)
				}
			}
		default: // char_001 葫小满 high single-target slash
			target := r.pickEnemyLocked(targetID)
			if target != nil {
				dmg := r.applyDamageLocked(hero, target, float64(hero.ATK)*1.95*atkMult)
				r.pushEventLocked(spec.Skill1Fx, hero.ActorID, target.ActorID, spec.Skill1Name, dmg, false, false, true, target.PosX, target.PosY)
			}
		}

	case "skill2":
		if r.TeamOrbEnergy < spec.Skill2Cost {
			r.executeHeroBasicLocked(hero, spec, targetID, atkMult)
			return
		}
		r.TeamOrbEnergy -= spec.Skill2Cost
		hero.AnimAction = "cast"
		r.addResonanceLocked(28)
		switch spec.ID {
		case "char_003": // 砚山 team shield
			for _, ally := range r.Heroes {
				if ally.Alive {
					sh := int(math.Round(float64(hero.DEF)*2.1 + 180))
					ally.Shield += sh
					hero.ShieldGranted += sh
					r.pushEventLocked(spec.Skill2Fx, hero.ActorID, ally.ActorID, spec.Skill2Name, sh, false, true, false, ally.PosX, ally.PosY)
				}
			}
		case "char_002", "char_004": // cleanse + heal/boost
			for _, ally := range r.Heroes {
				if ally.Alive {
					ally.DebuffTurns = 0
					ally.Stunned = false
					heal := int(math.Round(float64(ally.MaxHP)*0.18*healMult + 90))
					ally.HP += heal
					if ally.HP > ally.MaxHP {
						ally.HP = ally.MaxHP
					}
					ally.ATB += 150
					hero.HealingDone += heal
					r.pushEventLocked(spec.Skill2Fx, hero.ActorID, ally.ActorID, spec.Skill2Name, heal, true, false, false, ally.PosX, ally.PosY)
				}
			}
		default: // char_001 AOE gourd array
			for _, e := range r.Enemies {
				if e.Alive {
					dmg := r.applyDamageLocked(hero, e, float64(hero.ATK)*1.55*atkMult)
					r.pushEventLocked(spec.Skill2Fx, hero.ActorID, e.ActorID, spec.Skill2Name, dmg, false, false, true, e.PosX, e.PosY)
				}
			}
		}

	default:
		r.executeHeroBasicLocked(hero, spec, targetID, atkMult)
	}
}

func (r *Room) executeHeroBasicLocked(hero *actorRuntime, spec SpiritSpec, targetID string, atkMult float64) {
	hero.AnimAction = "attack"
	if r.TeamOrbEnergy < MaxOrbEnergy {
		r.TeamOrbEnergy++
	}
	r.addResonanceLocked(14)
	target := r.pickEnemyLocked(targetID)
	if target != nil {
		dmg := r.applyDamageLocked(hero, target, float64(hero.ATK)*1.12*atkMult)
		r.pushEventLocked(spec.BasicFx, hero.ActorID, target.ActorID, spec.BasicName, dmg, false, false, false, target.PosX, target.PosY)
	}
}

func (r *Room) executeResonanceLocked(caller *actorRuntime) {
	r.Resonance = 0
	caller.AnimAction = "cast"
	atkMult := 1.0 + float64(r.AtkBonusPct)/100.0
	basePower := float64(caller.ATK)*2.1*atkMult + 180
	for _, e := range r.Enemies {
		if e.Alive {
			dmg := r.applyDamageLocked(caller, e, basePower)
			r.pushEventLocked("fx_001_summon", caller.ActorID, e.ActorID, "乾坤共鸣阵", dmg, false, false, true, e.PosX, e.PosY)
		}
	}
	for _, ally := range r.Heroes {
		if ally.Alive {
			heal := int(math.Round(float64(ally.MaxHP) * 0.15))
			ally.HP += heal
			if ally.HP > ally.MaxHP {
				ally.HP = ally.MaxHP
			}
			caller.HealingDone += heal
		}
	}
}

func (r *Room) executeEnemyTurnLocked(enemy *actorRuntime) {
	target := r.pickHeroTargetLocked()
	if target == nil {
		return
	}
	if enemy.SpeciesID == "boss_001" && r.Tick%2 == 0 {
		enemy.AnimAction = "cast"
		for _, h := range r.Heroes {
			if h.Alive {
				dmg := r.applyDamageLocked(enemy, h, float64(enemy.ATK)*0.88)
				h.DebuffTurns = 2
				r.pushEventLocked("ink-debuff", enemy.ActorID, h.ActorID, "墨沼侵蚀", dmg, false, false, false, h.PosX, h.PosY)
			}
		}
		if target.Alive && !target.Guarding && r.rng.Intn(100) < 25 {
			target.Stunned = true
			r.pushEventLocked("control-lock", enemy.ActorID, target.ActorID, "玄墨禁锢", 0, false, false, false, target.PosX, target.PosY)
		}
		return
	}
	enemy.AnimAction = "attack"
	dmg := r.applyDamageLocked(enemy, target, float64(enemy.ATK)*1.0)
	r.pushEventLocked("hit-pulse", enemy.ActorID, target.ActorID, "妖煞扑击", dmg, false, false, false, target.PosX, target.PosY)
}

func (r *Room) applyDamageLocked(src, dst *actorRuntime, raw float64) int {
	mitigation := 100.0 / (100.0 + float64(dst.DEF)*0.65)
	dmg := int(math.Round(raw * mitigation))
	if dst.Guarding {
		dmg = int(math.Round(float64(dmg) * 0.55))
	}
	if dmg < 12 {
		dmg = 12
	}
	remaining := dmg
	if dst.Shield > 0 {
		if dst.Shield >= remaining {
			dst.Shield -= remaining
			remaining = 0
		} else {
			remaining -= dst.Shield
			dst.Shield = 0
		}
	}
	dst.HP -= remaining
	if dst.HP <= 0 {
		dst.HP = 0
		dst.Alive = false
		dst.AnimAction = "defeat"
		dst.EverDowned = true
		if dst.SpeciesID == "boss_001" {
			r.BossDefeated = true
		}
	} else {
		dst.AnimAction = "hit"
	}
	src.DamageDealt += dmg
	return dmg
}

func (r *Room) addResonanceLocked(base int) {
	mult := 1.0 + float64(r.SynergyResPct+r.ResonanceBonusPct)/100.0
	r.Resonance += int(math.Round(float64(base) * mult))
	if r.Resonance > MaxResonance {
		r.Resonance = MaxResonance
	}
}

func (r *Room) checkWaveAndOutcomeLocked() *SettlementPayload {
	if r.Phase == "finished" {
		return nil
	}
	heroesAlive := 0
	for _, h := range r.Heroes {
		if h.Alive {
			heroesAlive++
		}
	}
	if heroesAlive == 0 {
		return r.finishLocked("defeat")
	}

	enemiesAlive := 0
	for _, e := range r.Enemies {
		if e.Alive {
			enemiesAlive++
		}
	}
	if enemiesAlive > 0 {
		return nil
	}

	// Wave cleared!
	if !r.EndlessMode && r.Wave >= r.TargetWaves {
		return r.finishLocked("victory")
	}

	// Open between-wave co-op Curio 3-choice vote
	r.Phase = "curio_vote"
	r.ActiveActorID = ""
	r.CurioVotes = make(map[string]string)
	r.CurioOptions = r.rollCurioOptionsLocked()
	r.CurioTimerMs = CurioVoteTimeoutMs
	r.pushEventLocked("reward-spark", "system", "team", fmt.Sprintf("第 %d 波清剿 · 开启联机奇遇", r.Wave), 0, false, false, false, 0.5, 0.5)
	return nil
}

func (r *Room) rollCurioOptionsLocked() []CurioSpec {
	perm := r.rng.Perm(len(CurioCatalog))
	opts := make([]CurioSpec, 0, 3)
	for i := 0; i < 3 && i < len(perm); i++ {
		opts = append(opts, CurioCatalog[perm[i]])
	}
	return opts
}

func (r *Room) allAliveHeroesVotedLocked() bool {
	for _, h := range r.Heroes {
		if h.Alive {
			if _, ok := r.CurioVotes[h.PlayerID]; !ok {
				return false
			}
		}
	}
	return true
}

func (r *Room) resolveCurioVoteLocked() {
	if len(r.CurioOptions) == 0 {
		r.Phase = "active"
		r.spawnWaveLocked(r.Wave + 1)
		return
	}
	counts := make(map[string]int)
	for _, cid := range r.CurioVotes {
		counts[cid]++
	}
	chosen := r.CurioOptions[0]
	best := -1
	for _, opt := range r.CurioOptions {
		if c := counts[opt.ID]; c > best {
			best = c
			chosen = opt
		}
	}
	r.ActiveCurios = append(r.ActiveCurios, chosen)
	switch chosen.Kind {
	case "atk_pct":
		r.AtkBonusPct += chosen.Value
	case "spd_pct":
		r.SpdBonusPct += chosen.Value
	case "wave_shield":
		r.WaveShieldBonus += chosen.Value
	case "heal_pct":
		r.HealBonusPct += chosen.Value
		for _, h := range r.Heroes {
			if h.Alive {
				h.HP += int(math.Round(float64(h.MaxHP) * 0.30))
				if h.HP > h.MaxHP {
					h.HP = h.MaxHP
				}
			}
		}
	case "resonance_pct":
		r.ResonanceBonusPct += chosen.Value
	case "shards_pct":
		r.ShardsBonusPct += chosen.Value
	}
	r.CurioVotes = make(map[string]string)
	r.CurioOptions = r.CurioOptions[:0]
	r.Phase = "active"
	r.spawnWaveLocked(r.Wave + 1)
}

func (r *Room) finishLocked(result string) *SettlementPayload {
	r.Phase = "finished"
	r.Result = result
	r.ActiveActorID = ""
	if result == "victory" || result == "extracted" {
		for _, h := range r.Heroes {
			if h.Alive {
				h.AnimAction = "victory"
			}
		}
		r.pushEventLocked("battle-victory-reveal", "system", "team", "秘境告捷", 0, false, false, false, 0.5, 0.5)
	} else {
		r.pushEventLocked("battle-defeat-reveal", "system", "team", "暂退休整", 0, false, false, false, 0.5, 0.5)
	}
	if r.settled {
		return nil
	}
	r.settled = true

	mvpID := ""
	bestScore := -1
	noDown := true
	players := make([]SettlementPlayer, 0, len(r.Heroes))
	for _, h := range r.Heroes {
		if h.EverDowned {
			noDown = false
		}
		score := h.DamageDealt + h.HealingDone*2 + h.ShieldGranted*2
		if score > bestScore {
			bestScore = score
			mvpID = h.PlayerID
		}
		players = append(players, SettlementPlayer{
			PlayerID:      h.PlayerID,
			SpiritID:      h.SpeciesID,
			DamageDealt:   h.DamageDealt,
			HealingDone:   h.HealingDone,
			ShieldGranted: h.ShieldGranted,
			Survived:      h.Alive,
		})
	}

	wavesCleared := r.Wave
	if result == "defeat" && wavesCleared > 0 {
		wavesCleared--
	}
	rewardMult := 1.0 + float64(r.ShardsBonusPct)/100.0
	for _, af := range AffixCatalog {
		if HasAffix(r.Affixes, af.ID) {
			rewardMult += float64(af.RewardPct) / 100.0
		}
	}
	baseShards := 60 + wavesCleared*40 + r.BonusShards
	if result == "defeat" {
		baseShards = 35 + wavesCleared*25 + r.BonusShards
	}
	shards := int(math.Round(float64(baseShards) * rewardMult))
	cosmeticCoins := 20 + wavesCleared*15
	passXP := 80 + wavesCleared*50
	if result == "defeat" {
		passXP = 50 + wavesCleared*30
	}

	payload := SettlementPayload{
		BattleID:          r.BattleID,
		RoomCode:          r.RoomCode,
		RegionID:          r.Region.ID,
		Result:            result,
		WavesCleared:      wavesCleared,
		DurationMs:        r.ElapsedMs,
		EndlessMode:       r.EndlessMode,
		BossDefeated:      r.BossDefeated,
		NoDownClear:       noDown && (result == "victory" || result == "extracted"),
		SharedVisualTheme: r.SharedVisualTheme,
		VisualCombatBonus: 0, // Hard invariant: ZERO Pay-to-Win
		MvpPlayerID:       mvpID,
		SpiritShards:      shards,
		CosmeticCoins:     cosmeticCoins,
		PassXP:            passXP,
		Players:           players,
	}
	return &payload
}

func (r *Room) pickEnemyLocked(targetID string) *actorRuntime {
	if targetID != "" {
		for _, e := range r.Enemies {
			if e.Alive && e.ActorID == targetID {
				return e
			}
		}
	}
	for _, e := range r.Enemies {
		if e.Alive {
			return e
		}
	}
	return nil
}

func (r *Room) pickHeroTargetLocked() *actorRuntime {
	for _, h := range r.Heroes {
		if h.Alive && h.TauntTurns > 0 {
			h.TauntTurns--
			return h
		}
	}
	alive := make([]*actorRuntime, 0, len(r.Heroes))
	for _, h := range r.Heroes {
		if h.Alive {
			alive = append(alive, h)
		}
	}
	if len(alive) == 0 {
		return nil
	}
	return alive[r.rng.Intn(len(alive))]
}

func (r *Room) findHeroByActorLocked(actorID string) *actorRuntime {
	for _, h := range r.Heroes {
		if h.ActorID == actorID {
			return h
		}
	}
	return nil
}

func (r *Room) findHeroByPlayerLocked(playerID string) *actorRuntime {
	for _, h := range r.Heroes {
		if h.PlayerID == playerID {
			return h
		}
	}
	return nil
}

func (r *Room) pushEventLocked(fxID, src, dst, actionName string, amount int, isHeal, isShield, isCrit bool, x, y float64) {
	r.EventSeq++
	r.RecentEvents = append(r.RecentEvents, FxEvent{
		Seq:         r.EventSeq,
		FxID:        fxID,
		SourceActor: src,
		TargetActor: dst,
		ActionName:  actionName,
		Amount:      amount,
		IsHeal:      isHeal,
		IsShield:    isShield,
		IsCrit:      isCrit,
		PosX:        x,
		PosY:        y,
		TimestampMs: time.Now().UnixMilli(),
	})
	if len(r.RecentEvents) > MaxRecentEvents {
		r.RecentEvents = r.RecentEvents[len(r.RecentEvents)-MaxRecentEvents:]
	}
}

func (r *Room) Snapshot() BattleSnapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.snapshotLocked()
}

func (r *Room) snapshotLocked() BattleSnapshot {
	actors := make([]ActorSnapshot, 0, len(r.Heroes)+len(r.Enemies))
	activePlayer := ""
	mvpID := ""
	bestScore := -1
	for _, h := range r.Heroes {
		actors = append(actors, h.ActorSnapshot)
		if h.ActorID == r.ActiveActorID {
			activePlayer = h.PlayerID
		}
		score := h.DamageDealt + h.HealingDone*2 + h.ShieldGranted*2
		if score > bestScore {
			bestScore = score
			mvpID = h.PlayerID
		}
	}
	for _, e := range r.Enemies {
		actors = append(actors, e.ActorSnapshot)
	}

	votes := make([]CurioVoteEntry, 0, len(r.CurioVotes))
	for pid, cid := range r.CurioVotes {
		votes = append(votes, CurioVoteEntry{PlayerID: pid, CurioID: cid})
	}

	events := make([]FxEvent, len(r.RecentEvents))
	copy(events, r.RecentEvents)
	signals := make([]QuickSignalEvent, len(r.RecentSignals))
	copy(signals, r.RecentSignals)
	activeCurios := make([]CurioSpec, len(r.ActiveCurios))
	copy(activeCurios, r.ActiveCurios)
	curioOpts := make([]CurioSpec, len(r.CurioOptions))
	copy(curioOpts, r.CurioOptions)
	affixes := make([]string, len(r.Affixes))
	copy(affixes, r.Affixes)

	return BattleSnapshot{
		Type:              "snapshot",
		BattleID:          r.BattleID,
		RoomCode:          r.RoomCode,
		RegionID:          r.Region.ID,
		RegionName:        r.Region.Name,
		PlateKey:          r.Region.PlateKey,
		Phase:             r.Phase,
		Result:            r.Result,
		Tick:              r.Tick,
		ElapsedMs:         r.ElapsedMs,
		DurationMinutes:   r.DurationMinutes,
		Wave:              r.Wave,
		TargetWaves:       r.TargetWaves,
		EndlessMode:       r.EndlessMode,
		CanExtract:        r.EndlessMode && r.Wave >= r.TargetWaves && r.Phase != "finished",
		ActiveActorID:     r.ActiveActorID,
		ActivePlayerID:    activePlayer,
		TurnRemainingMs:   r.TurnRemainingMs,
		TeamOrbEnergy:     r.TeamOrbEnergy,
		MaxOrbEnergy:      MaxOrbEnergy,
		Resonance:         r.Resonance,
		MaxResonance:      MaxResonance,
		SynergyName:       r.SynergyName,
		SynergyDesc:       r.SynergyDesc,
		Affixes:           affixes,
		SharedVisualTheme: r.SharedVisualTheme,
		SharedVisualOwner: r.SharedVisualOwner,
		VisualCombatBonus: 0, // Hard invariant: ZERO Pay-to-Win
		RerollsLeft:       r.RerollsLeft,
		SkipsLeft:         r.SkipsLeft,
		BonusShards:       r.BonusShards,
		ActiveCurios:      activeCurios,
		CurioOptions:      curioOpts,
		CurioVotes:        votes,
		Actors:            actors,
		RecentEvents:      events,
		RecentSignals:     signals,
		MvpPlayerID:       mvpID,
	}
}

func (r *Room) Broadcast(payload []byte) {
	r.mu.Lock()
	chans := make([]chan []byte, 0, len(r.subscribers))
	for _, ch := range r.subscribers {
		chans = append(chans, ch)
	}
	r.mu.Unlock()
	for _, ch := range chans {
		select {
		case ch <- payload:
		default:
			// Drop stale frame if client queue is saturated; next tick delivers full snapshot.
		}
	}
}
