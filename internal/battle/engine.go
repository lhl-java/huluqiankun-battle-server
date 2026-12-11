package battle

import (
	"context"
	"fmt"
	"math"
	"math/rand"
	"sync"
	"time"
)

const (
	MaxPlayersPerRoom    = 5
	ATBThreshold         = 1000
	MaxResonance         = 100
	MaxOrbEnergy         = 8
	StartingOrbEnergy    = 4
	MaxCurioRerolls      = 3
	MaxCurioSkips        = 2
	SignalCooldownMs     = 1500
	TurnTimeoutMs        = 15000
	AutoTurnDelayMs      = 250
	CurioVoteTimeoutMs   = 15000
	MaxRecentEvents      = 16
	MaxRecentSignals     = 6
	MaxVulnerableStacks = 5
	MaxGrowthStacks     = 5
	MaxCurioProcDepth   = 1
)

type CreateRoomRequest struct {
	RoomCode          string           `json:"roomCode"`
	RegionID          string           `json:"regionId"`
	DurationMinutes   int              `json:"durationMinutes"` // 3, 6, or 12
	Affixes           []string         `json:"affixes"`
	FormationID       string           `json:"formationId"`
	WeeklyAffixID     string           `json:"weeklyAffixId"` // Frozen at room creation; defaults to CurrentWeeklyWuXing(now)
	VowMask           int              `json:"vowMask"`       // 0..15 optional Trial Vows (0 P2W)
	ChallengeCardID   string           `json:"challengeCardId"`
	AllowSpectateChat *bool            `json:"allowSpectateChat,omitempty"` // nil defaults true; frozen at room start
	Puzzle            *PuzzleConfig    `json:"puzzle,omitempty"`            // optional fair 1..6-turn Tactical Puzzle
	SharedVisualTheme string           `json:"sharedVisualTheme"`
	SharedVisualOwner string           `json:"sharedVisualOwner"`
	Players           []RoomPlayerSeed `json:"players"`
}

type RoomPlayerSeed struct {
	PlayerID         string `json:"playerId"`
	Nickname         string `json:"nickname"`
	SpiritID         string `json:"spiritId"`
	SpiritLevel      int    `json:"spiritLevel"`
	OpeningSkillID   string `json:"openingSkillId"`
	Passive1ID       string `json:"passive1Id"`
	Passive2ID       string `json:"passive2Id"`
	EquippedSkinID   string `json:"equippedSkinId"`
	FormationSigilID string `json:"formationSigilId"`
	EmotePackID      string `json:"emotePackId"`
	DamageSkinID     string `json:"damageSkinId"`
	AIStance         string `json:"aiStance"` // balanced, aggressive, defensive
	AdFreeOwned      bool   `json:"adFreeOwned"`
	IsAI             bool   `json:"isAi"`
}

type ActorSnapshot struct {
	ActorID          string  `json:"actorId"`
	PlayerID         string  `json:"playerId"`
	Side             string  `json:"side"` // hero, enemy
	SpeciesID        string  `json:"speciesId"`
	Name             string  `json:"name"`
	Role             string  `json:"role"`
	DirectionID      string  `json:"directionId"`
	AnimAction       string  `json:"animAction"`
	EquippedSkinID   string  `json:"equippedSkinId"`
	FormationSigilID string  `json:"formationSigilId"`
	DamageSkinID     string  `json:"damageSkinId"`
	AIStance         string  `json:"aiStance"`
	OpeningSkillID   string  `json:"openingSkillId"`
	Passive1ID       string  `json:"passive1Id"`
	Passive2ID       string  `json:"passive2Id"`
	SlotIndex        int     `json:"slotIndex"`
	PosX             float64 `json:"posX"`
	PosY             float64 `json:"posY"`
	HP               int     `json:"hp"`
	MaxHP            int     `json:"maxHp"`
	Shield           int     `json:"shield"`
	ATB              int     `json:"atb"`
	Alive            bool    `json:"alive"`
	Connected        bool    `json:"connected"`
	Guarding         bool    `json:"guarding"`
	Stunned          bool    `json:"stunned"`
	DebuffTurns      int     `json:"debuffTurns"`
	WeakenTurns      int     `json:"weakenTurns"`
	VulnerableStacks int     `json:"vulnerableStacks"`
	GrowthStacks     int     `json:"growthStacks"`
	ReviveMark       bool    `json:"reviveMark"`
	ControlImmune    int     `json:"controlImmune"`
	ReflectTurns     int     `json:"reflectTurns"`
	Charging         bool    `json:"charging"`
	ChargeSkill      string  `json:"chargeSkill"`
	IntentTag        string  `json:"intentTag,omitempty"`
	AutoPlay         bool    `json:"autoPlay"`
	IsAI             bool    `json:"isAi"`
	DamageDealt      int     `json:"damageDealt"`
	HealingDone      int     `json:"healingDone"`
	ShieldGranted    int     `json:"shieldGranted"`
}

type FxEvent struct {
	Seq         int64   `json:"seq"`
	FxID        string  `json:"fxId"`
	SourceActor string  `json:"sourceActor"`
	TargetActor string  `json:"targetActor"`
	ActionName  string  `json:"actionName"`
	Amount      int     `json:"amount"`
	IsHeal      bool    `json:"isHeal"`
	IsShield    bool    `json:"isShield"`
	IsCrit      bool    `json:"isCrit"`
	PosX        float64 `json:"posX"`
	PosY        float64 `json:"posY"`
	TimestampMs int64   `json:"timestampMs"`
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
	Phase             string             `json:"phase"`  // active, curio_vote, finished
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
	FormationID       string             `json:"formationId"`
	FormationName     string             `json:"formationName"`
	WeeklyAffixID     string             `json:"weeklyAffixId"`
	WeeklyAffixName   string             `json:"weeklyAffixName"`
	WeeklyAffixDesc   string             `json:"weeklyAffixDesc"`
	PolarityMode      string             `json:"polarityMode"` // "", spirit_surge, blade_edge
	VowMask           int                `json:"vowMask"`
	VowNames          []string           `json:"vowNames"`
	ChallengeCardID      string             `json:"challengeCardId"`
	HeroTurnCount        int                `json:"heroTurnCount"`
	AdRerollUsed         bool               `json:"adRerollUsed"`
	AllowSpectateChat    bool               `json:"allowSpectateChat"`
	SpectatorCount       int                `json:"spectatorCount"`
	PuzzleID             string             `json:"puzzleId,omitempty"`
	PuzzleTitle          string             `json:"puzzleTitle,omitempty"`
	PuzzleMaxTurns       int                `json:"puzzleMaxTurns,omitempty"`
	PuzzleBannedAction   string             `json:"puzzleBannedAction,omitempty"`
	RewindUsed           bool               `json:"rewindUsed"`
	CanRewind            bool               `json:"canRewind"`
	CurioSchoolSynergies []string           `json:"curioSchoolSynergies"`
	TacticalMode         string             `json:"tacticalMode"`
	EnemyDirective       string             `json:"enemyDirective"`
	Affixes              []string           `json:"affixes"`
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
	IsAI          bool   `json:"isAi"`
}

type SettlementPayload struct {
	BattleID          string             `json:"battleId"`
	RoomCode          string             `json:"roomCode"`
	RegionID          string             `json:"regionId"`
	WeeklyAffixID     string             `json:"weeklyAffixId"`
	FormationID       string             `json:"formationId"`
	VowMask           int                `json:"vowMask"`
	VowCount          int                `json:"vowCount"`
	ChallengeCardID   string             `json:"challengeCardId"`
	PuzzleID          string             `json:"puzzleId,omitempty"`
	PuzzleSpecRevision int               `json:"puzzleSpecRevision,omitempty"`
	PuzzleIsVerify    bool               `json:"puzzleIsVerify,omitempty"`
	TotalHeroTurns    int                `json:"totalHeroTurns"`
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
	Type           string `json:"type"`   // action, resonance, curio_vote, curio_reroll, curio_reroll_ad, curio_skip, quick_signal, extract, toggle_auto, ping
	Action         string `json:"action"` // basic, skill1, skill2, skill3, guard
	TargetID       string `json:"targetId"`
	CurioID        string `json:"curioId"`
	SignalCode     string `json:"signalCode"`
	VoluntaryOptIn bool   `json:"voluntaryOptIn"`
	AdCompleted    bool   `json:"adCompleted"`
	ClientTime     int64  `json:"clientTime"`
}

type actorRuntime struct {
	ActorSnapshot
	ATK                 int
	DEF                 int
	SPD                 int
	SessionID           uint64
	EmotePackID         string
	AdFreeOwned         bool
	LastSignalMs        int64
	EverDowned          bool
	TauntTurns          int
	MirrorDiscount      bool
	EarthEmpowered      bool
	ChargeSuppressed    bool
	BossActionCount     int
	MobSkillCD          int
	LastGrowthCycle     int
	LastPursuitCycle    int
	LastGuardResCycle   int
	LastHealShieldCycle int
	LastShieldBladeCyc  int
	HealWrathReady      bool
}

type turnRewindSnapshot struct {
	Wave            int
	TeamOrbEnergy   int
	Resonance       int
	HeroTurnCounter int
	PolarityMode    string
	BossDefeated    bool
	OrbSpentAccum   int
	OrbEchoDiscount bool
	ActiveActorID   string
	Heroes          []actorRuntime
	Enemies         []actorRuntime
}

type Room struct {
	mu sync.Mutex

	BattleID          string
	RoomCode          string
	Region            RegionSpec
	Formation         FormationSpec
	WeeklyAffix       WeeklyWuXingSpec
	VowMask           int
	ChallengeCardID   string
	AllowSpectateChat bool
	Puzzle            *PuzzleConfig
	AdRerollUsed      bool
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
	PolarityMode    string
	HeroTurnCounter int
	ClaimedTargetID string

	AtkBonusPct       int
	SpdBonusPct       int
	HealBonusPct      int
	ResonanceBonusPct int
	WaveShieldBonus   int
	ShardsBonusPct    int
	BreakBonusPct     int
	VulnBonusPct      int

	OrbSpentAccum      int
	OrbEchoDiscount    bool
	procDepth          int
	LastBreakTideCycle int
	RewindUsed         bool
	lastTurnSnap       *turnRewindSnapshot
	tactics            tacticalMemory
	director           StrategicDirector
	ctx                context.Context
	cancel             context.CancelFunc

	RerollsLeft  int
	SkipsLeft    int
	BonusShards  int
	ActiveCurios []CurioSpec
	CurioOptions []CurioSpec
	CurioVotes   map[string]string
	BossDefeated bool

	Heroes  []*actorRuntime
	Enemies []*actorRuntime

	EventSeq      int64
	RecentEvents  []FxEvent
	RecentSignals []QuickSignalEvent

	rng           *rand.Rand
	nextSessionID uint64
	settled       bool
	onSettle      func(SettlementPayload)
	subscribers   map[uint64]chan []byte
	spectators    map[uint64]*spectatorRuntime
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
	formation := FindFormation(req.FormationID)
	weekly, ok := FindWeeklyWuXing(req.WeeklyAffixID)
	if !ok {
		// Freeze the current UTC+8 Monday 05:00 WuXing rotation onto this room instance
		weekly = CurrentWeeklyWuXing(time.Now())
	}

	if req.VowMask < 0 || req.VowMask > MaxVowMask {
		return nil, fmt.Errorf("invalid vowMask %d (must be 0..%d)", req.VowMask, MaxVowMask)
	}
	puzzleCfg, err := validateAndNormalizePuzzle(req.Puzzle)
	if err != nil {
		return nil, err
	}
	allowSpectateChat := true
	if req.AllowSpectateChat != nil {
		allowSpectateChat = *req.AllowSpectateChat
	}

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
	rngSeed := time.Now().UnixNano()
	if puzzleCfg != nil {
		targetWaves = 1
		endless = false
		rngSeed = puzzleSeed(puzzleCfg.PuzzleID, puzzleCfg.SpecRevision)
	}

	ctx, cancel := context.WithCancel(context.Background())
	r := &Room{
		BattleID:          battleID,
		RoomCode:          req.RoomCode,
		Region:            region,
		Formation:         formation,
		WeeklyAffix:       weekly,
		VowMask:           req.VowMask,
		ChallengeCardID:   req.ChallengeCardID,
		AllowSpectateChat: allowSpectateChat,
		Puzzle:            puzzleCfg,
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
		rng:               rand.New(rand.NewSource(rngSeed)),
		onSettle:          onSettle,
		subscribers:       make(map[uint64]chan []byte),
		spectators:        make(map[uint64]*spectatorRuntime),
		ctx:               ctx,
		cancel:            cancel,
	}

	if weekly.ID == "wuxing_water" {
		r.PolarityMode = "spirit_surge"
	}

	// Apply free Daoist Formation baseline effects
	switch formation.ID {
	case "tianfu":
		r.AtkBonusPct += 8
	case "dizai":
		r.WaveShieldBonus += 120
	case "yunchui":
		r.HealBonusPct += 14
	case "huyi":
		r.VulnBonusPct += 3
		r.ResonanceBonusPct += 10
	}

	distinctRoles := make(map[string]bool)
	for i, p := range req.Players {
		spec := FindSpirit(p.SpiritID)
		distinctRoles[spec.Role] = true
		level := p.SpiritLevel
		if puzzleCfg != nil {
			level = 5 // Fair standardized puzzle stats regardless of account progression
		}
		if level < 1 {
			level = 1
		}
		if level > 20 {
			level = 20
		}
		openingID, passive1ID, passive2ID := NormalizeSpiritLoadout(spec, p.OpeningSkillID, p.Passive1ID, p.Passive2ID)

		// Painless deterministic growth curve (never paywalled)
		lvlScale := 1.0 + float64(level-1)*0.04
		defScale := lvlScale
		if formation.ID == "dizai" {
			defScale *= 1.12
		}
		slot := region.HeroSlots[i%len(region.HeroSlots)]
		maxHP := int(math.Round(float64(spec.MaxHP) * lvlScale))
		aiStance := p.AIStance
		if aiStance != "aggressive" && aiStance != "defensive" {
			aiStance = "balanced"
		}
		hero := &actorRuntime{
			ActorSnapshot: ActorSnapshot{
				ActorID:          fmt.Sprintf("hero_%d", i+1),
				PlayerID:         p.PlayerID,
				Side:             "hero",
				SpeciesID:        spec.ID,
				Name:             p.Nickname,
				Role:             spec.Role,
				DirectionID:      "front_right_3_4",
				AnimAction:       "idle",
				EquippedSkinID:   p.EquippedSkinID,
				FormationSigilID: p.FormationSigilID,
				DamageSkinID:     p.DamageSkinID,
				AIStance:         aiStance,
				OpeningSkillID:   openingID,
				Passive1ID:     passive1ID,
				Passive2ID:     passive2ID,
				SlotIndex:      i,
				PosX:           slot[0],
				PosY:           slot[1],
				HP:             maxHP,
				MaxHP:          maxHP,
				Alive:          true,
				Connected:      p.IsAI,
				AutoPlay:       p.IsAI,
				IsAI:           p.IsAI,
			},
			ATK:         int(math.Round(float64(spec.ATK) * lvlScale)),
			DEF:         int(math.Round(float64(spec.DEF) * defScale)),
			SPD:         spec.SPD,
			EmotePackID: p.EmotePackID,
			AdFreeOwned: p.AdFreeOwned,
		}
		if hero.Name == "" {
			hero.Name = spec.Name
		}
		r.Heroes = append(r.Heroes, hero)
	}

	if len(distinctRoles) >= 4 {
		r.SynergyName = "五行圆满阵"
		r.SynergyDesc = "全 4 职能齐备：乾坤共鸣充能 +20%，每波全队护盾 +160"
		r.SynergyResPct = 20
		r.SynergyShield = 160
	} else if len(distinctRoles) == 3 {
		r.SynergyName = "三清同心阵"
		r.SynergyDesc = "3 职能互补：乾坤共鸣充能 +15%，每波全队护盾 +120"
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
	r.ClaimedTargetID = ""
	r.lastTurnSnap = nil

	// Reward unconsumed ReviveMark at wave boundary into Team Resonance
	if wave > 1 {
		for _, h := range r.Heroes {
			if h.Alive && h.ReviveMark {
				h.ReviveMark = false
				r.addResonanceLocked(25)
				r.pushEventLocked("growth-awakening", h.ActorID, h.ActorID, "回生余泽 · 共鸣 +25", 0, false, false, false, h.PosX, h.PosY)
			}
		}
	}

	// Apply wave shields & formation start bonuses
	totalWaveShield := r.SynergyShield + r.WaveShieldBonus
	for _, h := range r.Heroes {
		if h.Alive {
			h.Guarding = false
			h.AnimAction = "idle"
			if totalWaveShield > 0 {
				h.Shield += totalWaveShield
			}
			if r.Formation.ID == "fengyang" {
				h.ATB += 120
			}
		}
	}

	playerScale := 0.55 + 0.45*float64(len(r.Heroes))
	waveScale := 1.0 + float64(wave-1)*0.20
	diff := r.Region.DifficultyMult * playerScale * waveScale

	if r.Puzzle != nil {
		r.spawnPuzzleWaveLocked()
		return
	}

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
			e := &actorRuntime{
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
			}
			if r.WeeklyAffix.ID == "wuxing_metal" {
				e.Shield += int(math.Round(float64(e.MaxHP) * 0.08))
			}
			if r.VowMask&4 != 0 { // vow_iron_boss: +20% opening shield
				e.Shield += int(math.Round(float64(e.MaxHP) * 0.20))
			}
			r.Enemies = append(r.Enemies, e)
		}
		if bossCount == 1 {
			escortCount := 1
			if len(r.Heroes) >= 5 {
				escortCount = 2
			}
			escortSlots := []int{0, 2}
			for j := 0; j < escortCount; j++ {
				pos := r.Region.EnemySlots[escortSlots[j]%len(r.Region.EnemySlots)]
				hp := int(math.Round(650 * diff))
				escort := &actorRuntime{
					ActorSnapshot: ActorSnapshot{
						ActorID:     fmt.Sprintf("mob_%d_escort_%d", wave, j+1),
						Side:        "enemy",
						SpeciesID:   "mob_001",
						Name:        fmt.Sprintf("苔团护卫%d", j+1),
						Role:        "mob",
						DirectionID: "front_left_3_4",
						AnimAction:  "idle",
						SlotIndex:   j + 1,
						PosX:        pos[0],
						PosY:        pos[1],
						HP:          hp,
						MaxHP:       hp,
						Alive:       true,
					},
					ATK: int(math.Round(96 * r.Region.DifficultyMult)),
					DEF: 44,
					SPD: 92 + j*3,
				}
				if r.WeeklyAffix.ID == "wuxing_metal" {
					escort.Shield = int(math.Round(float64(escort.MaxHP) * 0.08))
				}
				r.Enemies = append(r.Enemies, escort)
			}
		}
	} else {
		mobCount := 2
		if len(r.Heroes) >= 5 {
			mobCount = 4
		} else if len(r.Heroes) >= 3 || wave >= 2 {
			mobCount = 3
		}
		for i := 0; i < mobCount; i++ {
			pos := r.Region.EnemySlots[i%len(r.Region.EnemySlots)]
			hp := int(math.Round(680 * diff))
			mob := &actorRuntime{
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
			}
			if r.WeeklyAffix.ID == "wuxing_metal" {
				mob.Shield = int(math.Round(float64(mob.MaxHP) * 0.08))
			}
			r.Enemies = append(r.Enemies, mob)
		}
	}

	// Execute each alive hero's free Opening Skill (capped so duplicate openings don't overstack wildly)
	appliedOpening := make(map[string]bool)
	for _, h := range r.Heroes {
		if !h.Alive {
			continue
		}
		switch h.OpeningSkillID {
		case "open_qingxin_barrier":
			if !appliedOpening[h.OpeningSkillID] {
				appliedOpening[h.OpeningSkillID] = true
				for _, ally := range r.Heroes {
					if ally.Alive {
						if ally.ControlImmune < 2 {
							ally.ControlImmune++
						}
						sh := r.scaleShieldLocked(160)
						ally.Shield += sh
						h.ShieldGranted += sh
					}
				}
				r.pushEventLocked("jade-shield", h.ActorID, h.ActorID, "开场·清心玄罩", 160, false, true, false, h.PosX, h.PosY)
			}
		case "open_gourd_omen":
			if !appliedOpening[h.OpeningSkillID] {
				appliedOpening[h.OpeningSkillID] = true
				if target := r.pickEnemyByPolicyLocked("", "highest_hp_enemy"); target != nil {
					r.addVulnerabilityLocked(target, 1)
					r.pushEventLocked("sigil-strengthen", h.ActorID, target.ActorID, "开场·青葫先机(破绽)", 0, false, false, false, target.PosX, target.PosY)
				}
				if r.TeamOrbEnergy < MaxOrbEnergy {
					r.TeamOrbEnergy++
				}
			}
		case "open_spring_blossom":
			if !appliedOpening[h.OpeningSkillID] {
				appliedOpening[h.OpeningSkillID] = true
				for _, ally := range r.Heroes {
					if ally.Alive {
						ally.ATB += 150
					}
				}
				r.pushEventLocked("peach-bloom", h.ActorID, h.ActorID, "开场·春风拂阵", 0, false, false, false, h.PosX, h.PosY)
			}
		case "open_mirror_copy":
			h.MirrorDiscount = true
			if !appliedOpening[h.OpeningSkillID] {
				appliedOpening[h.OpeningSkillID] = true
				r.addResonanceLocked(16)
				r.pushEventLocked("growth-awakening", h.ActorID, h.ActorID, "开场·玄镜映法", 0, false, false, false, h.PosX, h.PosY)
			}
		}
	}

	// Refresh Layer-1 tactical blackboard & kick off optional non-blocking LLM Strategic Director
	r.tactics.EnemyFocusActorID = ""
	r.tactics.EnemyFocusTurnsLeft = 0
	r.refreshLocalDirectiveLocked("wave_start", wave > 1)
	r.maybeTriggerAsyncDirectorLocked("wave_start")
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
				act, tgt := r.chooseSmartAutoActionLocked(h)
				r.executeHeroActionLocked(h, act, tgt)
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
	enemySpeedMult := affixMult
	if r.WeeklyAffix.ID == "wuxing_water" {
		enemySpeedMult *= 1.08
	}
	if r.VowMask&8 != 0 { // vow_tight_pace: enemies gain +15% ATB speed
		enemySpeedMult *= 1.15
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
		spd := float64(e.SPD) * enemySpeedMult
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
			r.pushEventLocked("control-lock", ready.ActorID, ready.ActorID, "禁锢解除", 0, false, false, false, ready.PosX, ready.PosY)
		} else if ready.Side == "hero" {
			ready.Guarding = false
			if ready.ReflectTurns > 0 {
				ready.ReflectTurns--
			}
			if r.TeamOrbEnergy < MaxOrbEnergy {
				r.TeamOrbEnergy++
			}
			r.ActiveActorID = ready.ActorID
			r.TurnRemainingMs = TurnTimeoutMs
			if ready.IsAI || ready.AutoPlay {
				r.TurnRemainingMs = r.computeHumanTurnDelayMsLocked(ready)
			} else if !ready.Connected && r.TurnRemainingMs > 2000 {
				r.TurnRemainingMs = 2000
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
		if r.Puzzle != nil && r.Puzzle.BannedAction != "" && cmd.Action == r.Puzzle.BannedAction {
			return r.snapshotLocked(), nil, fmt.Errorf("action %q is banned in this tactical puzzle", cmd.Action)
		}
		r.executeHeroActionLocked(hero, cmd.Action, cmd.TargetID)
		settlement := r.checkWaveAndOutcomeLocked()
		return r.snapshotLocked(), settlement, nil

	case "toggle_auto":
		hero.AutoPlay = !hero.AutoPlay
		if hero.AutoPlay && r.ActiveActorID == hero.ActorID && r.TurnRemainingMs > AutoTurnDelayMs {
			r.TurnRemainingMs = AutoTurnDelayMs
		}
		return r.snapshotLocked(), nil, nil

	case "resonance":
		if r.Phase != "active" {
			return r.snapshotLocked(), nil, fmt.Errorf("cannot trigger resonance in phase %s", r.Phase)
		}
		if r.VowMask&2 != 0 { // vow_no_resonance
			return r.snapshotLocked(), nil, fmt.Errorf("vow_no_resonance disables team resonance")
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

	case "curio_reroll_ad":
		// Voluntary on-demand 1x/battle bonus curio reroll (skipped instantly if player owns Permanent Ad-Free Card)
		if r.Phase != "curio_vote" {
			return r.snapshotLocked(), nil, fmt.Errorf("not in curio_vote phase")
		}
		if r.AdRerollUsed {
			return r.snapshotLocked(), nil, fmt.Errorf("bonus ad curio reroll already used this battle")
		}
		if !cmd.VoluntaryOptIn {
			return r.snapshotLocked(), nil, fmt.Errorf("forced ads forbidden: voluntaryOptIn required")
		}
		if !hero.AdFreeOwned && !cmd.AdCompleted {
			return r.snapshotLocked(), nil, fmt.Errorf("complete voluntary rewarded ad or own Permanent Ad-Free Card")
		}
		r.AdRerollUsed = true
		r.CurioVotes = make(map[string]string)
		r.CurioOptions = r.rollCurioOptionsLocked()
		r.CurioTimerMs = CurioVoteTimeoutMs
		label := "自愿激励奇遇重随"
		if hero.AdFreeOwned {
			label = "免广告特权卡直跳·奇遇重随"
		}
		r.pushEventLocked("reward-spark", hero.ActorID, "team", label, 0, false, false, false, 0.5, 0.5)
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
		// focus_fire claims priority target for smart AI & teammates (borrowed from battle-script CLAIMED_BY_ROLE)
		if cmd.SignalCode == "focus_fire" {
			if t := r.pickPriorityEnemyLocked(); t != nil {
				r.ClaimedTargetID = t.ActorID
			}
		}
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
		r.recordPlayerSignalForTacticsLocked(cmd.SignalCode)
		return r.snapshotLocked(), nil, nil

	case "rewind_turn":
		// Voluntary on-demand 1x/battle undo-last-turn ("乾坤倒转"): forbidden on Challenge Card speedruns and Tactical Puzzles!
		if r.Phase != "active" {
			return r.snapshotLocked(), nil, fmt.Errorf("rewind_turn only allowed in active battle phase")
		}
		if r.ChallengeCardID != "" {
			return r.snapshotLocked(), nil, fmt.Errorf("rewind_turn disabled in Challenge Card speedrun rooms")
		}
		if r.Puzzle != nil {
			return r.snapshotLocked(), nil, fmt.Errorf("rewind_turn disabled in Tactical Puzzle rooms")
		}
		if r.RewindUsed {
			return r.snapshotLocked(), nil, fmt.Errorf("rewind_turn already used this battle (max 1/battle)")
		}
		if r.lastTurnSnap == nil {
			return r.snapshotLocked(), nil, fmt.Errorf("no previous hero turn snapshot available to rewind")
		}
		if !cmd.VoluntaryOptIn {
			return r.snapshotLocked(), nil, fmt.Errorf("forced ads forbidden: voluntaryOptIn required")
		}
		if !hero.AdFreeOwned && !cmd.AdCompleted {
			return r.snapshotLocked(), nil, fmt.Errorf("complete voluntary rewarded ad or own Permanent Ad-Free Card")
		}
		r.restoreRewindSnapshotLocked()
		r.RewindUsed = true
		r.lastTurnSnap = nil
		label := "⏳ 乾坤倒转·回溯上一回合"
		if hero.AdFreeOwned {
			label = "⏳ 免广特权直跳·乾坤倒转回溯上一回合"
		}
		r.pushEventLocked("growth-awakening", hero.ActorID, "team", label, 0, false, false, false, 0.5, 0.45)
		r.pushAICalloutLocked("enemy", "", "竟能逆转乾坤？！再来过！")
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

func (r *Room) canAffordSkillLocked(hero *actorRuntime, baseCost int) bool {
	return r.TeamOrbEnergy >= r.effectiveSkillCostLocked(hero, baseCost)
}

func (r *Room) effectiveSkillCostLocked(hero *actorRuntime, baseCost int) int {
	if baseCost <= 0 {
		return 0
	}
	cost := baseCost
	if hero.MirrorDiscount {
		cost--
	}
	if r.OrbEchoDiscount {
		cost--
	}
	if r.PolarityMode == "spirit_surge" {
		cost--
	}
	if cost < 1 {
		cost = 1
	}
	return cost
}

func (r *Room) consumeSkillCostLocked(hero *actorRuntime, baseCost int) bool {
	cost := r.effectiveSkillCostLocked(hero, baseCost)
	if r.TeamOrbEnergy < cost {
		return false
	}
	r.TeamOrbEnergy -= cost
	if hero.MirrorDiscount {
		hero.MirrorDiscount = false
	}
	if r.OrbEchoDiscount {
		r.OrbEchoDiscount = false
	}
	// V4 Curio curio_orb_echo: every 6 cumulative orbs spent grants -1 cost next skill + team ATB +120!
	if cost > 0 && r.hasCurioLocked("curio_orb_echo") {
		r.OrbSpentAccum += cost
		if r.OrbSpentAccum >= 6 {
			r.OrbSpentAccum -= 6
			r.OrbEchoDiscount = true
			for _, ally := range r.Heroes {
				if ally.Alive {
					ally.ATB += 120
				}
			}
			r.pushEventLocked("bell-water", hero.ActorID, "team", "润脉连珠·全队拉条+120", 0, false, false, false, 0.5, 0.45)
		}
	}
	// V4 School Resonance harmony_surge (>=2): every active skill adds +10 bonus Team Resonance!
	if cost > 0 && r.hasCurioSchoolLocked("harmony_surge") {
		r.addResonanceLocked(10)
	}
	return true
}

func (r *Room) executeHeroActionLocked(hero *actorRuntime, action string, targetID string) {
	// Capture lightweight 1-turn rewind snapshot before executing a hero action (allows 1x/battle undo)
	if !r.RewindUsed && r.ChallengeCardID == "" && r.Puzzle == nil && !hero.IsAI {
		r.captureRewindSnapshotLocked(hero.ActorID)
	}
	spec := FindSpirit(hero.SpeciesID)
	r.ActiveActorID = ""
	r.TurnRemainingMs = 0
	r.HeroTurnCounter++

	atkMult := 1.0 + float64(r.AtkBonusPct)/100.0
	if hero.EarthEmpowered {
		atkMult *= 1.10
		hero.EarthEmpowered = false
	}
	if hero.HealWrathReady {
		atkMult *= 1.28
		hero.HealWrathReady = false
	}
	healMult := 1.0 + float64(r.HealBonusPct)/100.0
	if hero.DebuffTurns > 0 {
		atkMult *= 0.85
		hero.DebuffTurns--
	}

	if r.WeeklyAffix.ID == "wuxing_fire" {
		r.addResonanceLocked(4)
	}

	switch action {
	case "guard":
		hero.Guarding = true
		hero.AnimAction = "guard"
		if !spec.HasGuardAction {
			hero.AnimAction = "cast"
		}
		ironMult := 1.0
		if r.heroHasPassive(hero, "pas_iron_counter") {
			ironMult += float64(hero.GrowthStacks) * 0.12
		}
		sh := r.scaleShieldLocked(int(math.Round((float64(hero.DEF)*1.6 + 140) * ironMult)))
		hero.Shield += sh
		hero.ShieldGranted += sh
		r.addResonanceLocked(16)
		r.pushEventLocked("jade-shield", hero.ActorID, hero.ActorID, "玄门守势", sh, false, true, false, hero.PosX, hero.PosY)

	case "skill1":
		if !r.consumeSkillCostLocked(hero, spec.Skill1Cost) {
			r.executeHeroBasicLocked(hero, spec, targetID, atkMult)
		} else {
			hero.AnimAction = "cast"
			r.addResonanceLocked(22)
			switch spec.ID {
			case "char_002": // 桃枝 桃华绽放: AOE + 1 Vulnerability stack each
				for _, e := range r.Enemies {
					if e.Alive {
						dmg, crit := r.applyHeroAttackLocked(hero, e, float64(hero.ATK)*1.22*atkMult, 1.0, false)
						r.addVulnerabilityLocked(e, 1)
						r.pushEventLocked(spec.Skill1Fx, hero.ActorID, e.ActorID, spec.Skill1Name, dmg, false, false, crit, e.PosX, e.PosY)
						r.maybeTriggerVulnerabilityPursuitLocked(hero, e)
					}
				}
			case "char_003": // 砚山 玄砚镇岳: Taunt + suppress charging Boss 30%
				hero.TauntTurns = 2
				target := r.pickEnemyByPolicyLocked(targetID, "highest_atk_enemy")
				if target != nil {
					if target.Charging {
						target.ChargeSuppressed = true
					}
					dmg, crit := r.applyHeroAttackLocked(hero, target, float64(hero.ATK)*1.45*atkMult, 1.2, false)
					r.pushEventLocked(spec.Skill1Fx, hero.ActorID, target.ActorID, spec.Skill1Name, dmg, false, false, crit, target.PosX, target.PosY)
				}
			case "char_004": // 铃溪 灵泉回春: Team heal + 1.35x emergency boost below 50% HP
				for _, ally := range r.Heroes {
					if ally.Alive {
						base := float64(ally.MaxHP)*0.24*healMult + 120
						if float64(ally.HP)/float64(ally.MaxHP) < 0.50 {
							base *= 1.35
						}
						healed := r.applyHealLocked(hero, ally, int(math.Round(base)))
						r.pushEventLocked(spec.Skill1Fx, hero.ActorID, ally.ActorID, spec.Skill1Name, healed, true, false, false, ally.PosX, ally.PosY)
					}
				}
				if r.WeeklyAffix.ID == "wuxing_wood" {
					r.addResonanceLocked(6)
				}
			default: // char_001 葫小满 青玉剑诀: high single-target + 2 Vulnerability stacks
				target := r.pickEnemyByPolicyLocked(targetID, "lowest_hp_enemy")
				if target != nil {
					dmg, crit := r.applyHeroAttackLocked(hero, target, float64(hero.ATK)*1.95*atkMult, 1.0, false)
					r.addVulnerabilityLocked(target, 2)
					r.pushEventLocked(spec.Skill1Fx, hero.ActorID, target.ActorID, spec.Skill1Name, dmg, false, false, true || crit, target.PosX, target.PosY)
					r.maybeTriggerVulnerabilityPursuitLocked(hero, target)
				}
			}
		}

	case "skill2":
		if !r.consumeSkillCostLocked(hero, spec.Skill2Cost) {
			r.executeHeroBasicLocked(hero, spec, targetID, atkMult)
		} else {
			hero.AnimAction = "cast"
			r.addResonanceLocked(28)
			switch spec.ID {
			case "char_003": // 砚山 青玉护佑: Team shield + ControlImmune
				ironMult := 1.0
				if r.heroHasPassive(hero, "pas_iron_counter") {
					ironMult += float64(hero.GrowthStacks) * 0.12
				}
				for _, ally := range r.Heroes {
					if ally.Alive {
						sh := r.scaleShieldLocked(int(math.Round((float64(hero.DEF)*2.1 + 180) * ironMult)))
						ally.Shield += sh
						if ally.ControlImmune < 2 {
							ally.ControlImmune++
						}
						hero.ShieldGranted += sh
						r.pushEventLocked(spec.Skill2Fx, hero.ActorID, ally.ActorID, spec.Skill2Name, sh, false, true, false, ally.PosX, ally.PosY)
						r.maybeTriggerShieldBladeLocked(hero, ally)
					}
				}
			case "char_002", "char_004": // 春风净邪 / 净莲祈福: Team cleanse + heal + ATB boost
				atbGain := 150
				if spec.ID == "char_002" {
					atbGain = 180
				}
				cleansedAny := false
				for _, ally := range r.Heroes {
					if ally.Alive {
						hadDebuff := ally.DebuffTurns > 0 || ally.Stunned
						ally.DebuffTurns = 0
						ally.Stunned = false
						base := float64(ally.MaxHP)*0.18*healMult + 90
						if hadDebuff {
							cleansedAny = true
							if r.heroHasPassive(hero, "pas_cleanse_haste") {
								base += float64(ally.MaxHP) * 0.08
							}
						}
						healed := r.applyHealLocked(hero, ally, int(math.Round(base)))
						ally.ATB += atbGain
						r.pushEventLocked(spec.Skill2Fx, hero.ActorID, ally.ActorID, spec.Skill2Name, healed, true, false, false, ally.PosX, ally.PosY)
					}
				}
				if cleansedAny && r.heroHasPassive(hero, "pas_cleanse_haste") {
					r.addResonanceLocked(10)
				}
				if r.WeeklyAffix.ID == "wuxing_wood" {
					r.addResonanceLocked(6)
				}
			default: // char_001 乾坤葫阵: AOE + detonate >=2 vulnerability for armor-piercing crit (leaves 1 stack)
				for _, e := range r.Enemies {
					if e.Alive {
						mult := 1.50
						pierce := false
						if e.VulnerableStacks >= 2 {
							mult = 1.72
							pierce = true
							e.VulnerableStacks = 1
						}
						dmg, _ := r.applyHeroAttackLocked(hero, e, float64(hero.ATK)*mult*atkMult, 1.0, pierce)
						r.pushEventLocked(spec.Skill2Fx, hero.ActorID, e.ActorID, spec.Skill2Name, dmg, false, false, true, e.PosX, e.PosY)
					}
				}
			}
		}

	case "skill3":
		if !r.consumeSkillCostLocked(hero, spec.Skill3Cost) {
			r.executeHeroBasicLocked(hero, spec, targetID, atkMult)
		} else {
			hero.AnimAction = "cast"
			r.addResonanceLocked(26)
			switch spec.ID {
			case "char_001": // 葫小满 玄镜破甲斩: 2.4x shield break + interrupts charging Boss
				target := r.pickEnemyByPolicyLocked(targetID, "highest_shield_enemy")
				if target != nil {
					wasCharging := target.Charging
					dmg, _ := r.applyHeroAttackLocked(hero, target, float64(hero.ATK)*1.75*atkMult, 2.4, true)
					r.pushEventLocked(spec.Skill3Fx, hero.ActorID, target.ActorID, spec.Skill3Name, dmg, false, false, true, target.PosX, target.PosY)
					if wasCharging && target.Alive {
						r.interruptBossChargeLocked(hero, target)
					}
				}
			case "char_002": // 桃枝 花影迷踪步: Weaken highest ATK enemy + ATB pull self & lowest ally + 1 orb refund
				target := r.pickEnemyByPolicyLocked(targetID, "highest_atk_enemy")
				if target != nil {
					target.WeakenTurns = 2
					dmg, crit := r.applyHeroAttackLocked(hero, target, float64(hero.ATK)*1.55*atkMult, 1.0, false)
					r.addVulnerabilityLocked(target, 1)
					r.pushEventLocked(spec.Skill3Fx, hero.ActorID, target.ActorID, spec.Skill3Name, dmg, false, false, crit, target.PosX, target.PosY)
				}
				hero.ATB += 220
				if ally := r.pickLowestHPAllyLocked(); ally != nil && ally.ActorID != hero.ActorID {
					ally.ATB += 220
				}
				if r.TeamOrbEnergy < MaxOrbEnergy {
					r.TeamOrbEnergy++
				}
			case "char_003": // 砚山 山岳反震壁: 2-turn reflect barrier + taunt + heavy shield
				hero.TauntTurns = 2
				hero.ReflectTurns = 2
				ironMult := 1.0
				if r.heroHasPassive(hero, "pas_iron_counter") {
					ironMult += float64(hero.GrowthStacks) * 0.12
				}
				sh := r.scaleShieldLocked(int(math.Round((float64(hero.DEF)*2.5 + 220) * ironMult)))
				hero.Shield += sh
				hero.ShieldGranted += sh
				r.pushEventLocked(spec.Skill3Fx, hero.ActorID, hero.ActorID, spec.Skill3Name, sh, false, true, false, hero.PosX, hero.PosY)
			case "char_004": // 铃溪 生生不息印: Revive mark + shield on lowest HP ally (saves from lethal!)
				ally := r.pickAllyLocked(targetID)
				if ally == nil {
					ally = r.pickLowestHPAllyLocked()
				}
				if ally != nil {
					ally.ReviveMark = true
					sh := r.scaleShieldLocked(240)
					ally.Shield += sh
					hero.ShieldGranted += sh
					r.pushEventLocked(spec.Skill3Fx, hero.ActorID, ally.ActorID, spec.Skill3Name, sh, false, true, false, ally.PosX, ally.PosY)
					r.maybeTriggerShieldBladeLocked(hero, ally)
				}
			}
		}

	default:
		r.executeHeroBasicLocked(hero, spec, targetID, atkMult)
	}

	// Formation 天覆阵: every 3rd team action strikes lowest-HP enemy with bonus thunder damage
	if r.Formation.ID == "tianfu" && r.HeroTurnCounter%3 == 0 {
		if target := r.pickEnemyByPolicyLocked("", "lowest_hp_enemy"); target != nil {
			dmg := r.applyDamageLocked(hero, target, 95, 1.0, true)
			r.pushEventLocked("sigil-strengthen", hero.ActorID, target.ActorID, "天覆天雷", dmg, false, false, false, target.PosX, target.PosY)
		}
	}

	// Water week polarity rotation: swap every 2 team turns
	if r.WeeklyAffix.ID == "wuxing_water" && r.HeroTurnCounter%2 == 0 {
		if r.PolarityMode == "spirit_surge" {
			r.PolarityMode = "blade_edge"
			r.pushEventLocked("sigil-strengthen", "system", "team", "灵水易势·剑意锋芒(普攻+30%)", 0, false, false, false, 0.5, 0.35)
		} else {
			r.PolarityMode = "spirit_surge"
			r.pushEventLocked("bell-water", "system", "team", "灵水易势·灵气激荡(技能耗火-1)", 0, false, false, false, 0.5, 0.35)
		}
	}

	r.recordHeroActionForTacticsLocked(hero, action)
	r.refreshEnemyIntentsLocked()
}

func (r *Room) executeHeroBasicLocked(hero *actorRuntime, spec SpiritSpec, targetID string, atkMult float64) {
	hero.AnimAction = "attack"
	if r.TeamOrbEnergy < MaxOrbEnergy {
		r.TeamOrbEnergy++
	}
	r.addResonanceLocked(14)
	if r.PolarityMode == "blade_edge" {
		atkMult *= 1.30
	}
	target := r.pickEnemyLocked(targetID)
	if target == nil {
		return
	}
	dmg, crit := r.applyHeroAttackLocked(hero, target, float64(hero.ATK)*1.12*atkMult, 1.0, false)
	r.pushEventLocked(spec.BasicFx, hero.ActorID, target.ActorID, spec.BasicName, dmg, false, false, crit, target.PosX, target.PosY)

	// Spirit-specific basic flavor
	switch spec.ID {
	case "char_001":
		if target.Alive && target.VulnerableStacks > 0 {
			r.addVulnerabilityLocked(target, 1)
			r.maybeTriggerVulnerabilityPursuitLocked(hero, target)
		}
	case "char_002":
		// Splash onto lowest-HP other enemy
		for _, e := range r.Enemies {
			if e.Alive && e.ActorID != target.ActorID {
				sdmg, _ := r.applyHeroAttackLocked(hero, e, float64(hero.ATK)*0.45*atkMult, 1.0, false)
				r.pushEventLocked("peach-bloom", hero.ActorID, e.ActorID, "桃影溅射", sdmg, false, false, false, e.PosX, e.PosY)
				break
			}
		}
	case "char_003":
		sh := r.scaleShieldLocked(int(math.Round(float64(hero.DEF) * 0.8)))
		hero.Shield += sh
		hero.ShieldGranted += sh
	case "char_004":
		if ally := r.pickLowestHPAllyLocked(); ally != nil {
			healed := r.applyHealLocked(hero, ally, int(math.Round(float64(ally.MaxHP)*0.08)))
			r.pushEventLocked("healing-pulse", hero.ActorID, ally.ActorID, "清铃微润", healed, true, false, false, ally.PosX, ally.PosY)
		}
	}
}

func (r *Room) applyHeroAttackLocked(hero, target *actorRuntime, raw float64, shieldMult float64, armorPierce bool) (int, bool) {
	isCrit := false
	// Growing passive: pas_break_edge (max +1 stack per turn cycle, cap 5, +5% armor pierce per stack)
	if r.heroHasPassive(hero, "pas_break_edge") && hero.LastGrowthCycle != r.HeroTurnCounter {
		hero.LastGrowthCycle = r.HeroTurnCounter
		if hero.GrowthStacks < MaxGrowthStacks {
			hero.GrowthStacks++
		}
	}
	// Reactive passive: pas_breaker_wrath (+24% vs shielded or charging enemy)
	if r.heroHasPassive(hero, "pas_breaker_wrath") && (target.Shield > 0 || target.Charging) {
		raw *= 1.24
		isCrit = true
	}
	// Curio: mirror_breaker (+35% shield break & +20% vs charging)
	if r.BreakBonusPct > 0 {
		shieldMult *= 1.0 + float64(r.BreakBonusPct)/100.0
		if target.Charging {
			raw *= 1.20
		}
	}
	// Vulnerability stacks damage amplification (cross-teammate synergy!)
	if target.VulnerableStacks > 0 {
		perStack := 10 + r.VulnBonusPct
		raw *= 1.0 + float64(target.VulnerableStacks*perStack)/100.0
		if r.WeeklyAffix.ID == "wuxing_metal" {
			raw *= 1.18
			isCrit = true
		}
	}

	// V4 School Resonance sword_break (>=2): >=3 vuln ignores 25% extra DEF; bastion_counter (>=2): +25% Shield bonus dmg (cap 450)
	if target.VulnerableStacks >= 3 && r.hasCurioSchoolLocked("sword_break") {
		armorPierce = true
		raw *= 1.12
	}
	if hero.Shield > 0 && r.hasCurioSchoolLocked("bastion_counter") {
		bonus := float64(hero.Shield) * 0.25
		if bonus > 450 {
			bonus = 450
		}
		raw += bonus
	}

	hadShield := target.Shield > 0
	wasCharging := target.Charging
	dmg := r.applyDamageLocked(hero, target, raw, shieldMult, armorPierce)

	// V4 School Resonance sword_break (>=2): execute non-boss enemies <=15% HP
	if target.Alive && target.Role != "boss" && r.hasCurioSchoolLocked("sword_break") && float64(target.HP)/float64(target.MaxHP) <= 0.15 {
		execDmg := target.HP
		target.HP = 0
		target.Alive = false
		target.AnimAction = "defeat"
		hero.DamageDealt += execDmg
		r.pushEventLocked("jade-slash", hero.ActorID, target.ActorID, "剑破共鸣·残血斩杀", execDmg, false, false, true, target.PosX, target.PosY)
	}

	// V4 Curio curio_break_tide: any shield break grants +3 team orbs & +250 team ATB!
	if hadShield && target.Shield == 0 {
		r.maybeTriggerBreakTideLocked(hero)
	}

	// Breaking a charging Boss's shield interrupts its charge!
	if hadShield && wasCharging && target.Alive && target.Shield == 0 {
		r.interruptBossChargeLocked(hero, target)
	}
	return dmg, isCrit
}

func (r *Room) interruptBossChargeLocked(breaker, boss *actorRuntime) {
	if !boss.Charging {
		return
	}
	boss.Charging = false
	boss.ChargeSkill = ""
	boss.ChargeSuppressed = false
	boss.Stunned = true
	r.tactics.BossInterruptedCount++
	r.addResonanceLocked(25)
	r.pushEventLocked("control-lock", breaker.ActorID, boss.ActorID, "蓄力打断！共鸣+25", 0, false, false, true, boss.PosX, boss.PosY)
	r.pushAICalloutLocked("enemy", boss.ActorID, "哼，竟敢断我墨海蓄力！小的们护阵！")
	r.maybeTriggerBreakTideLocked(breaker)
	r.refreshEnemyIntentsLocked()
}

func (r *Room) maybeTriggerVulnerabilityPursuitLocked(actor, target *actorRuntime) {
	if !target.Alive || target.VulnerableStacks < 3 {
		return
	}
	for _, h := range r.Heroes {
		if !h.Alive || !r.heroHasPassive(h, "pas_pursuit_vulnerable") {
			continue
		}
		if h.LastPursuitCycle == r.HeroTurnCounter {
			continue
		}
		// Prefer teammate pursuit in multi-player; allow self in solo
		if len(r.Heroes) > 1 && h.ActorID == actor.ActorID {
			continue
		}
		h.LastPursuitCycle = r.HeroTurnCounter
		dmg := r.applyDamageLocked(h, target, float64(h.ATK)*0.65, 1.0, false)
		r.pushEventLocked("jade-slash", h.ActorID, target.ActorID, "破绽追击印", dmg, false, false, true, target.PosX, target.PosY)
		break
	}
}

func (r *Room) applyHealLocked(healer, ally *actorRuntime, amount int) int {
	if amount <= 0 || !ally.Alive {
		return 0
	}
	if r.VowMask&1 != 0 { // vow_no_heal: disable skill healing (shields & revive mark still work!)
		return 0
	}
	missing := ally.MaxHP - ally.HP
	actual := amount
	overflow := 0
	if actual > missing {
		overflow = actual - missing
		actual = missing
	}
	ally.HP += actual
	healer.HealingDone += actual

	// Passive pas_healing_shield: convert 50% overheal into shield (once per action cycle)
	if overflow > 0 && r.heroHasPassive(healer, "pas_healing_shield") && healer.LastHealShieldCycle != r.HeroTurnCounter {
		healer.LastHealShieldCycle = r.HeroTurnCounter
		sh := r.scaleShieldLocked(overflow / 2)
		if sh > 0 {
			ally.Shield += sh
			healer.ShieldGranted += sh
		}
	}
	// V4 Curio curio_heal_wrath: healed ally gains +28% next attack damage
	if actual > 0 && r.hasCurioLocked("curio_heal_wrath") {
		ally.HealWrathReady = true
	}
	// V4 Curio curio_shield_blade: healing an ally triggers free jade sword follow-up (procDepth <= 1)
	if actual > 0 {
		r.maybeTriggerShieldBladeLocked(healer, ally)
	}
	return actual
}

func (r *Room) scaleShieldLocked(base int) int {
	if r.Formation.ID == "yunchui" {
		return int(math.Round(float64(base) * 1.14))
	}
	return base
}

func (r *Room) addVulnerabilityLocked(target *actorRuntime, stacks int) {
	if target == nil || !target.Alive || stacks <= 0 {
		return
	}
	target.VulnerableStacks += stacks
	if target.VulnerableStacks > MaxVulnerableStacks {
		target.VulnerableStacks = MaxVulnerableStacks
	}
	// V4 Curio curio_vuln_detonate: hitting 5 stacks automatically detonates for 10% MaxHP true dmg (cap 900) + drops to 2 + +18 Resonance!
	if target.VulnerableStacks >= MaxVulnerableStacks && r.hasCurioLocked("curio_vuln_detonate") && r.procDepth < MaxCurioProcDepth {
		r.procDepth++
		defer func() { r.procDepth-- }()
		target.VulnerableStacks = 2
		blast := int(math.Round(float64(target.MaxHP) * 0.10))
		if blast > 900 {
			blast = 900
		}
		if blast < 80 {
			blast = 80
		}
		target.HP -= blast
		if target.HP <= 0 {
			target.HP = 0
			target.Alive = false
			target.AnimAction = "defeat"
			if target.SpeciesID == "boss_001" {
				r.BossDefeated = true
			}
		}
		r.addResonanceLocked(18)
		r.pushEventLocked("fx_001_summon", "system", target.ActorID, "破绽引爆·五层爆裂", blast, false, false, true, target.PosX, target.PosY)
	}
}

func (r *Room) executeResonanceLocked(caller *actorRuntime) {
	r.Resonance = 0
	caller.AnimAction = "cast"
	atkMult := 1.0 + float64(r.AtkBonusPct)/100.0
	if r.WeeklyAffix.ID == "wuxing_fire" {
		atkMult *= 1.25
	}
	if r.hasCurioSchoolLocked("harmony_surge") {
		atkMult *= 1.35
	}
	basePower := float64(caller.ATK)*2.1*atkMult + 180
	for _, e := range r.Enemies {
		if e.Alive {
			dmg := r.applyDamageLocked(caller, e, basePower, 1.5, true)
			r.pushEventLocked("fx_001_summon", caller.ActorID, e.ActorID, "乾坤共鸣阵", dmg, false, false, true, e.PosX, e.PosY)
		}
	}
	for _, ally := range r.Heroes {
		if ally.Alive {
			r.applyHealLocked(caller, ally, int(math.Round(float64(ally.MaxHP)*0.15)))
		}
	}
	// V4 Curio curio_resonance_twin: adds 2 Vulnerability to all enemies + 200 team shield + +2 team orbs!
	if r.hasCurioLocked("curio_resonance_twin") {
		for _, e := range r.Enemies {
			if e.Alive {
				r.addVulnerabilityLocked(e, 2)
			}
		}
		for _, ally := range r.Heroes {
			if ally.Alive {
				ally.Shield += 200
			}
		}
		r.TeamOrbEnergy += 2
		if r.TeamOrbEnergy > MaxOrbEnergy {
			r.TeamOrbEnergy = MaxOrbEnergy
		}
		r.pushEventLocked("reward-spark", caller.ActorID, "team", "双葫同鸣·破绽+盾+灵火", 200, false, true, false, 0.5, 0.45)
	}
	r.pushAICalloutLocked("ally", "", "乾坤共鸣成了，乘胜追击！")
}

func (r *Room) executeEnemyTurnLocked(enemy *actorRuntime) {
	target, taunted := r.pickSmartHeroTargetLocked(enemy, true)
	if target == nil {
		return
	}
	defer r.refreshEnemyIntentsLocked()

	enemyAtkMult := 1.0
	if r.WeeklyAffix.ID == "wuxing_fire" {
		enemyAtkMult *= 1.10
	}
	if enemy.WeakenTurns > 0 {
		enemyAtkMult *= 0.82
		enemy.WeakenTurns--
	}

	if enemy.SpeciesID == "boss_001" {
		enemy.BossActionCount++
		// Wood week challenge: Boss heals 5% HP every 3rd Boss turn (capped at 4 procs to prevent solo-support stalemates)
		if r.WeeklyAffix.ID == "wuxing_wood" && enemy.BossActionCount%3 == 0 && enemy.BossActionCount <= 12 && enemy.HP < enemy.MaxHP {
			heal := int(math.Round(float64(enemy.MaxHP) * 0.05))
			enemy.HP += heal
			if enemy.HP > enemy.MaxHP {
				enemy.HP = enemy.MaxHP
			}
			r.pushEventLocked("healing-pulse", enemy.ActorID, enemy.ActorID, "木周·妖木回生", heal, true, false, false, enemy.PosX, enemy.PosY)
		}
		// Anti-stalemate escalation: if a boss wave drags past 18 boss actions, escalate pressure so fights resolve decisively
		if enemy.BossActionCount >= 18 && enemy.BossActionCount%3 == 0 {
			r.AtkBonusPct += 8
			enemy.ATK = int(math.Round(float64(enemy.ATK) * 1.06))
			r.pushEventLocked("sigil-strengthen", enemy.ActorID, "team", "阵眼破僵·双攻激增", 0, false, false, false, 0.5, 0.45)
		}

		// Phase 2 of telegraphed charge: unleash 墨海倾天!
		if enemy.Charging {
			enemy.Charging = false
			skillName := enemy.ChargeSkill
			if skillName == "" {
				skillName = "墨海倾天"
			}
			enemy.ChargeSkill = ""
			powerMult := 1.32 * enemyAtkMult
			if r.WeeklyAffix.ID == "wuxing_earth" {
				powerMult *= 1.12
			}
			if enemy.ChargeSuppressed {
				powerMult *= 0.70
				enemy.ChargeSuppressed = false
			}
			enemy.AnimAction = "cast"
			for _, h := range r.Heroes {
				if h.Alive {
					dmg := r.applyEnemyHitToHeroLocked(enemy, h, float64(enemy.ATK)*powerMult, true)
					r.pushEventLocked("ink-debuff", enemy.ActorID, h.ActorID, skillName, dmg, false, false, !h.Guarding, h.PosX, h.PosY)
				}
			}
			return
		}

		// Phase 1: Enter 1-turn Telegraphed Charge (honors vow_iron_boss tighter cadence,
		// and adapts slightly when players are low on orbs for counter-play tension)
		chargeInterval := 3
		chargeMod := 2
		if r.VowMask&4 != 0 {
			chargeInterval = 2
			chargeMod = 0
		}
		opportunisticCharge := enemy.BossActionCount >= 2 && r.TeamOrbEnergy <= 1 && enemy.MaxHP > 0 && float64(enemy.HP)/float64(enemy.MaxHP) < 0.55 && enemy.BossActionCount%2 == 0
		if enemy.BossActionCount%chargeInterval == chargeMod || opportunisticCharge {
			enemy.Charging = true
			enemy.ChargeSkill = "墨海倾天"
			enemy.ChargeSuppressed = false
			enemy.AnimAction = "cast"
			chargeShield := int(math.Round(float64(enemy.MaxHP) * 0.12))
			if chargeShield < 220 {
				chargeShield = 220
			}
			enemy.Shield += chargeShield
			r.pushEventLocked("ink-debuff", enemy.ActorID, enemy.ActorID, "墨沼魁蓄力【墨海倾天】！", chargeShield, false, true, false, enemy.PosX, enemy.PosY)
			r.pushAICalloutLocked("enemy", enemy.ActorID, "墨海将倾，尔等可留够破阵灵火？")

			// Pursuit passive pas_pursuit_break triggers against newly charging Boss!
			for _, h := range r.Heroes {
				if h.Alive && r.heroHasPassive(h, "pas_pursuit_break") && h.LastPursuitCycle != r.HeroTurnCounter {
					h.LastPursuitCycle = r.HeroTurnCounter
					dmg := r.applyDamageLocked(h, enemy, float64(h.ATK)*0.70, 1.4, false)
					r.addVulnerabilityLocked(enemy, 1)
					r.pushEventLocked("sigil-strengthen", h.ActorID, enemy.ActorID, "蓄力断阵印", dmg, false, false, true, enemy.PosX, enemy.PosY)
					break
				}
			}
			return
		}

		// Utility-scored choice between Focused Strike and Ink AOE
		bossAct := r.chooseBossNonChargeActionLocked(enemy, target, taunted)
		if bossAct == "focused_strike" {
			enemy.AnimAction = "attack"
			dmg := r.applyEnemyHitToHeroLocked(enemy, target, float64(enemy.ATK)*1.12*enemyAtkMult, false)
			target.DebuffTurns = 2
			r.pushEventLocked("hit-pulse", enemy.ActorID, target.ActorID, "墨刃点杀", dmg, false, false, !target.Guarding, target.PosX, target.PosY)
			if target.Alive && !target.Guarding && r.rng.Intn(100) < 25 {
				if target.ControlImmune > 0 {
					target.ControlImmune--
					r.pushEventLocked("jade-shield", target.ActorID, target.ActorID, "稳心免疫禁锢", 0, false, true, false, target.PosX, target.PosY)
				} else {
					target.Stunned = true
					r.pushEventLocked("control-lock", enemy.ActorID, target.ActorID, "玄墨禁锢", 0, false, false, false, target.PosX, target.PosY)
				}
			}
			return
		}

		// Standard Boss ink AOE + control check
		enemy.AnimAction = "cast"
		for _, h := range r.Heroes {
			if h.Alive {
				dmg := r.applyEnemyHitToHeroLocked(enemy, h, float64(enemy.ATK)*0.86*enemyAtkMult, false)
				h.DebuffTurns = 2
				r.pushEventLocked("ink-debuff", enemy.ActorID, h.ActorID, "墨沼侵蚀", dmg, false, false, false, h.PosX, h.PosY)
			}
		}
		if target.Alive && !target.Guarding && r.rng.Intn(100) < 25 {
			if target.ControlImmune > 0 {
				target.ControlImmune--
				r.pushEventLocked("jade-shield", target.ActorID, target.ActorID, "稳心免疫禁锢", 0, false, true, false, target.PosX, target.PosY)
			} else {
				target.Stunned = true
				r.pushEventLocked("control-lock", enemy.ActorID, target.ActorID, "玄墨禁锢", 0, false, false, false, target.PosX, target.PosY)
			}
		}
		return
	}

	// Regular mob / Boss escort: Utility-scored 4-move tactical AI
	if enemy.MobSkillCD > 0 {
		enemy.MobSkillCD--
	}
	mobAct, mobTgt := r.chooseMobActionLocked(enemy, target, taunted)
	switch mobAct {
	case "protect_boss":
		if mobTgt != nil && mobTgt.Alive {
			enemy.MobSkillCD = 3
			enemy.AnimAction = "cast"
			sh := int(math.Round(float64(mobTgt.MaxHP) * 0.07))
			if sh < 90 {
				sh = 90
			}
			if sh > 180 {
				sh = 180
			}
			mobTgt.Shield += sh
			r.pushEventLocked("jade-shield", enemy.ActorID, mobTgt.ActorID, "苔盾护主", sh, false, true, false, mobTgt.PosX, mobTgt.PosY)
			return
		}
	case "shield_crack":
		enemy.MobSkillCD = 2
		enemy.AnimAction = "attack"
		dmg := r.applyDamageLocked(enemy, target, float64(enemy.ATK)*0.85*enemyAtkMult, 1.85, false)
		r.pushEventLocked("sigil-strengthen", enemy.ActorID, target.ActorID, "破甲妖爪", dmg, false, false, target.Shield == 0, target.PosX, target.PosY)
		return
	case "disrupt":
		enemy.MobSkillCD = 3
		enemy.AnimAction = "cast"
		dmg := r.applyEnemyHitToHeroLocked(enemy, target, float64(enemy.ATK)*0.78*enemyAtkMult, false)
		if target.Alive {
			target.DebuffTurns = 2
			target.ATB -= 120
			if target.ATB < 0 {
				target.ATB = 0
			}
		}
		r.pushEventLocked("ink-debuff", enemy.ActorID, target.ActorID, "迷烟扰心", dmg, false, false, false, target.PosX, target.PosY)
		return
	}

	enemy.AnimAction = "attack"
	dmg := r.applyEnemyHitToHeroLocked(enemy, target, float64(enemy.ATK)*1.0*enemyAtkMult, false)
	r.pushEventLocked("hit-pulse", enemy.ActorID, target.ActorID, "妖煞扑击", dmg, false, false, false, target.PosX, target.PosY)
}

func (r *Room) applyEnemyHitToHeroLocked(enemy, hero *actorRuntime, raw float64, isTelegraphedBlast bool) int {
	// Guarding against telegraphed charge blast gives 65% mitigation (vs standard 45%)
	if isTelegraphedBlast && (hero.Guarding || hero.ReflectTurns > 0) {
		raw *= 0.64
	}
	dmg := r.applyDamageLocked(enemy, hero, raw, 1.0, false)

	// Growing passive pas_iron_counter: +1 stack on hit (max 1 per cycle, cap 5)
	if hero.Alive && r.heroHasPassive(hero, "pas_iron_counter") && hero.LastGrowthCycle != r.HeroTurnCounter {
		hero.LastGrowthCycle = r.HeroTurnCounter
		if hero.GrowthStacks < MaxGrowthStacks {
			hero.GrowthStacks++
		}
	}

	// Guard / Reflect counterplay bonuses
	if hero.Alive && (hero.Guarding || hero.ReflectTurns > 0) {
		counterBurstMult := 1.0
		if r.hasCurioLocked("curio_guard_counter_burst") {
			counterBurstMult = 2.0
			if enemy.Alive {
				r.addVulnerabilityLocked(enemy, 2)
			}
		}
		if hero.ReflectTurns > 0 && enemy.Alive {
			ironMult := 1.0
			if r.heroHasPassive(hero, "pas_iron_counter") {
				ironMult += float64(hero.GrowthStacks) * 0.12
			}
			cdmg := r.applyDamageLocked(hero, enemy, float64(hero.DEF)*1.35*ironMult*counterBurstMult, 1.0, false)
			r.addResonanceLocked(6)
			r.pushEventLocked("inkstone-pulse", hero.ActorID, enemy.ActorID, "山岳反震", cdmg, false, false, counterBurstMult > 1.0, enemy.PosX, enemy.PosY)
		} else if isTelegraphedBlast && hero.Guarding && enemy.Alive {
			cdmg := r.applyDamageLocked(hero, enemy, float64(hero.DEF)*1.45*counterBurstMult, 1.0, false)
			r.pushEventLocked("inkstone-pulse", hero.ActorID, enemy.ActorID, "化劲反震", cdmg, false, false, true, enemy.PosX, enemy.PosY)
		}

		if r.heroHasPassive(hero, "pas_guard_resonance") && hero.LastGuardResCycle != r.HeroTurnCounter {
			hero.LastGuardResCycle = r.HeroTurnCounter
			if r.TeamOrbEnergy < MaxOrbEnergy {
				r.TeamOrbEnergy++
			}
			r.addResonanceLocked(14)
		}

		if r.WeeklyAffix.ID == "wuxing_earth" {
			for _, ally := range r.Heroes {
				if ally.Alive {
					ally.Shield += 120
					ally.EarthEmpowered = true
				}
			}
			r.pushEventLocked("jade-shield", hero.ActorID, hero.ActorID, "土周·厚土镇岳", 120, false, true, false, hero.PosX, hero.PosY)
		}
	}
	return dmg
}

func (r *Room) applyDamageLocked(src, dst *actorRuntime, raw float64, shieldMult float64, armorPierce bool) int {
	effDef := float64(dst.DEF)
	if armorPierce {
		effDef *= 0.65
	}
	if src.Side == "hero" && r.heroHasPassive(src, "pas_break_edge") && src.GrowthStacks > 0 {
		effDef *= math.Max(0.50, 1.0-float64(src.GrowthStacks)*0.05)
	}
	mitigation := 100.0 / (100.0 + effDef*0.65)
	dmg := int(math.Round(raw * mitigation))
	if dst.Guarding {
		dmg = int(math.Round(float64(dmg) * 0.55))
	}
	if dmg < 12 {
		dmg = 12
	}

	remaining := dmg
	if dst.Shield > 0 {
		effectiveShieldDmg := int(math.Round(float64(remaining) * shieldMult))
		if dst.Shield >= effectiveShieldDmg {
			dst.Shield -= effectiveShieldDmg
			remaining = 0
		} else {
			absorbed := int(math.Round(float64(dst.Shield) / math.Max(1.0, shieldMult)))
			dst.Shield = 0
			remaining -= absorbed
			if remaining < 0 {
				remaining = 0
			}
		}
	}

	dst.HP -= remaining
	if dst.HP <= 0 {
		// ReviveMark (生生不息) rescues hero from lethal blow!
		if dst.Side == "hero" && dst.ReviveMark {
			dst.ReviveMark = false
			reviveHP := int(math.Round(float64(dst.MaxHP) * 0.35))
			if reviveHP < 1 {
				reviveHP = 1
			}
			dst.HP = reviveHP
			dst.Alive = true
			dst.AnimAction = "cast"
			r.pushEventLocked("growth-awakening", dst.ActorID, dst.ActorID, "生生不息免死", reviveHP, true, false, false, dst.PosX, dst.PosY)
			// V4 Curio curio_revive_resonance: ReviveMark trigger fills Team Resonance to 100 + 260 team shield!
			if r.hasCurioLocked("curio_revive_resonance") {
				r.Resonance = MaxResonance
				for _, ally := range r.Heroes {
					if ally.Alive {
						ally.Shield += 260
					}
				}
				r.pushEventLocked("fx_001_summon", dst.ActorID, "team", "绝处逢生印·共鸣满格！", 260, false, true, true, 0.5, 0.45)
			}
		} else {
			dst.HP = 0
			dst.Alive = false
			dst.AnimAction = "defeat"
			dst.EverDowned = true
			if dst.SpeciesID == "boss_001" {
				r.BossDefeated = true
			}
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
		if r.Puzzle != nil && r.Puzzle.MaxHeroTurns > 0 && r.HeroTurnCounter >= r.Puzzle.MaxHeroTurns {
			return r.finishLocked("defeat")
		}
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
	owned := make(map[string]bool, len(r.ActiveCurios))
	for _, c := range r.ActiveCurios {
		owned[c.ID] = true
	}
	unowned := make([]CurioSpec, 0, len(CurioCatalog))
	fallback := make([]CurioSpec, 0, len(r.ActiveCurios))
	for _, c := range CurioCatalog {
		if owned[c.ID] {
			fallback = append(fallback, c)
		} else {
			unowned = append(unowned, c)
		}
	}
	opts := make([]CurioSpec, 0, 3)
	for _, idx := range r.rng.Perm(len(unowned)) {
		if len(opts) >= 3 {
			break
		}
		opts = append(opts, unowned[idx])
	}
	if len(opts) < 3 {
		for _, idx := range r.rng.Perm(len(fallback)) {
			if len(opts) >= 3 {
				break
			}
			opts = append(opts, fallback[idx])
		}
	}
	return opts
}

func (r *Room) allAliveHeroesVotedLocked() bool {
	for _, h := range r.Heroes {
		if h.Alive && !h.IsAI {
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
	case "break_pct":
		r.BreakBonusPct += chosen.Value
	case "vuln_bonus":
		r.VulnBonusPct += chosen.Value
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
	if r.cancel != nil {
		r.cancel()
	}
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
		if !h.IsAI && score > bestScore {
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
			IsAI:          h.IsAI,
		})
	}
	if mvpID == "" && len(r.Heroes) > 0 {
		mvpID = r.Heroes[0].PlayerID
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
	cosmeticCoins := int(math.Round(float64(20+wavesCleared*15) * (1.0 + float64(r.WeeklyAffix.BonusCoinsPct)/100.0)))
	passXP := 80 + wavesCleared*50
	if result == "defeat" {
		passXP = 50 + wavesCleared*30
	}
	var puzzleID string
	var puzzleRev int
	var puzzleVerify bool
	if r.Puzzle != nil {
		// Fair Tactical Puzzle Workshop: strictly 0 shards, 0 coins, 0 XP (zero farming inflation!)
		shards = 0
		cosmeticCoins = 0
		passXP = 0
		puzzleID = r.Puzzle.PuzzleID
		puzzleRev = r.Puzzle.SpecRevision
		puzzleVerify = r.Puzzle.IsAuthorVerify
	}

	payload := SettlementPayload{
		BattleID:           r.BattleID,
		RoomCode:           r.RoomCode,
		RegionID:           r.Region.ID,
		WeeklyAffixID:      r.WeeklyAffix.ID,
		FormationID:        r.Formation.ID,
		VowMask:            r.VowMask,
		VowCount:           VowCountForMask(r.VowMask),
		ChallengeCardID:    r.ChallengeCardID,
		PuzzleID:           puzzleID,
		PuzzleSpecRevision: puzzleRev,
		PuzzleIsVerify:     puzzleVerify,
		TotalHeroTurns:     r.HeroTurnCounter,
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

func (r *Room) hasCurioLocked(id string) bool {
	for _, c := range r.ActiveCurios {
		if c.ID == id {
			return true
		}
	}
	return false
}

func (r *Room) activeCurioSchoolsLocked() []string {
	counts := make(map[string]int)
	for _, c := range r.ActiveCurios {
		if c.School != "" {
			counts[c.School]++
		}
	}
	out := make([]string, 0, len(CurioSchoolCatalog))
	for _, sc := range CurioSchoolCatalog {
		if counts[sc.ID] >= sc.Threshold {
			out = append(out, sc.ID)
		}
	}
	return out
}

func (r *Room) hasCurioSchoolLocked(schoolID string) bool {
	for _, s := range r.activeCurioSchoolsLocked() {
		if s == schoolID {
			return true
		}
	}
	return false
}

// maybeTriggerShieldBladeLocked fires a free jade-sword follow-up when a teammate shields or heals an ally (procDepth <= 1).
func (r *Room) maybeTriggerShieldBladeLocked(caster, recipient *actorRuntime) {
	if !r.hasCurioLocked("curio_shield_blade") || r.procDepth >= MaxCurioProcDepth {
		return
	}
	if recipient == nil || !recipient.Alive || recipient.LastShieldBladeCyc == r.HeroTurnCounter {
		return
	}
	if len(r.Heroes) > 1 && caster != nil && caster.ActorID == recipient.ActorID {
		return
	}
	target := r.pickPriorityEnemyLocked()
	if target == nil {
		return
	}
	r.procDepth++
	defer func() { r.procDepth-- }()
	recipient.LastShieldBladeCyc = r.HeroTurnCounter
	dmg := r.applyDamageLocked(recipient, target, float64(recipient.ATK)*0.70, 1.0, false)
	r.pushEventLocked("jade-slash", recipient.ActorID, target.ActorID, "盾剑同鸣·飞剑追击", dmg, false, false, true, target.PosX, target.PosY)
}

// maybeTriggerBreakTideLocked refills +3 team orbs & pulls all allies +250 ATB on shield break or Boss charge interrupt.
func (r *Room) maybeTriggerBreakTideLocked(breaker *actorRuntime) {
	if !r.hasCurioLocked("curio_break_tide") || r.procDepth >= MaxCurioProcDepth || r.LastBreakTideCycle == r.HeroTurnCounter {
		return
	}
	r.LastBreakTideCycle = r.HeroTurnCounter
	r.procDepth++
	defer func() { r.procDepth-- }()
	r.TeamOrbEnergy += 3
	if r.TeamOrbEnergy > MaxOrbEnergy {
		r.TeamOrbEnergy = MaxOrbEnergy
	}
	for _, ally := range r.Heroes {
		if ally.Alive {
			ally.ATB += 250
		}
	}
	src := "system"
	if breaker != nil {
		src = breaker.ActorID
	}
	r.pushEventLocked("sigil-strengthen", src, "team", "破势回潮·全队灵火+3拉条+250", 0, false, false, true, 0.5, 0.45)
}

func (r *Room) captureRewindSnapshotLocked(activeActorID string) {
	snap := &turnRewindSnapshot{
		Wave:            r.Wave,
		TeamOrbEnergy:   r.TeamOrbEnergy,
		Resonance:       r.Resonance,
		HeroTurnCounter: r.HeroTurnCounter,
		PolarityMode:    r.PolarityMode,
		BossDefeated:    r.BossDefeated,
		OrbSpentAccum:   r.OrbSpentAccum,
		OrbEchoDiscount: r.OrbEchoDiscount,
		ActiveActorID:   activeActorID,
		Heroes:          make([]actorRuntime, len(r.Heroes)),
		Enemies:         make([]actorRuntime, len(r.Enemies)),
	}
	for i, h := range r.Heroes {
		snap.Heroes[i] = *h
	}
	for i, e := range r.Enemies {
		snap.Enemies[i] = *e
	}
	r.lastTurnSnap = snap
}

func (r *Room) restoreRewindSnapshotLocked() {
	if r.lastTurnSnap == nil {
		return
	}
	s := r.lastTurnSnap
	r.Wave = s.Wave
	r.TeamOrbEnergy = s.TeamOrbEnergy
	r.Resonance = s.Resonance
	r.HeroTurnCounter = s.HeroTurnCounter
	r.PolarityMode = s.PolarityMode
	r.BossDefeated = s.BossDefeated
	r.OrbSpentAccum = s.OrbSpentAccum
	r.OrbEchoDiscount = s.OrbEchoDiscount
	r.ActiveActorID = s.ActiveActorID
	r.TurnRemainingMs = TurnTimeoutMs
	for i := range s.Heroes {
		if i < len(r.Heroes) {
			// Preserve live WS session & auto-play preference across rewind
			liveSession := r.Heroes[i].SessionID
			liveConn := r.Heroes[i].Connected
			liveAuto := r.Heroes[i].AutoPlay
			*r.Heroes[i] = s.Heroes[i]
			r.Heroes[i].SessionID = liveSession
			r.Heroes[i].Connected = liveConn
			r.Heroes[i].AutoPlay = liveAuto
		}
	}
	r.Enemies = make([]*actorRuntime, len(s.Enemies))
	for i := range s.Enemies {
		cp := s.Enemies[i]
		r.Enemies[i] = &cp
	}
}

func (r *Room) heroHasPassive(h *actorRuntime, passiveID string) bool {
	return h != nil && (h.Passive1ID == passiveID || h.Passive2ID == passiveID)
}

func (r *Room) findChargingEnemyLocked() *actorRuntime {
	for _, e := range r.Enemies {
		if e.Alive && e.Charging {
			return e
		}
	}
	return nil
}

func (r *Room) pickPriorityEnemyLocked() *actorRuntime {
	if c := r.findChargingEnemyLocked(); c != nil {
		return c
	}
	var best *actorRuntime
	for _, e := range r.Enemies {
		if !e.Alive {
			continue
		}
		if best == nil || e.VulnerableStacks > best.VulnerableStacks || (e.VulnerableStacks == best.VulnerableStacks && e.HP < best.HP) {
			best = e
		}
	}
	return best
}

func (r *Room) pickEnemyByPolicyLocked(targetID, policy string) *actorRuntime {
	if targetID != "" {
		if explicit := r.pickEnemyLocked(targetID); explicit != nil {
			return explicit
		}
	}
	var best *actorRuntime
	for _, e := range r.Enemies {
		if !e.Alive {
			continue
		}
		if best == nil {
			best = e
			continue
		}
		switch policy {
		case "lowest_hp_enemy":
			if e.HP < best.HP {
				best = e
			}
		case "highest_hp_enemy":
			if e.HP > best.HP {
				best = e
			}
		case "highest_shield_enemy":
			if (e.Charging && !best.Charging) || (e.Charging == best.Charging && e.Shield > best.Shield) {
				best = e
			}
		case "highest_atk_enemy":
			if e.ATK > best.ATK {
				best = e
			}
		}
	}
	return best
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

func (r *Room) pickAllyLocked(targetID string) *actorRuntime {
	if targetID == "" {
		return nil
	}
	for _, h := range r.Heroes {
		if h.Alive && h.ActorID == targetID {
			return h
		}
	}
	return nil
}

func (r *Room) pickLowestHPAllyLocked() *actorRuntime {
	var best *actorRuntime
	bestRatio := 2.0
	for _, h := range r.Heroes {
		if !h.Alive {
			continue
		}
		ratio := float64(h.HP) / float64(h.MaxHP)
		if best == nil || ratio < bestRatio {
			best = h
			bestRatio = ratio
		}
	}
	return best
}

func (r *Room) anyAllyDebuffedLocked() bool {
	for _, h := range r.Heroes {
		if h.Alive && (h.DebuffTurns > 0 || h.Stunned) {
			return true
		}
	}
	return false
}

func (r *Room) aliveEnemyCountLocked() int {
	n := 0
	for _, e := range r.Enemies {
		if e.Alive {
			n++
		}
	}
	return n
}

func (r *Room) hasAnyVulnerableEnemyLocked(minStacks int) bool {
	for _, e := range r.Enemies {
		if e.Alive && e.VulnerableStacks >= minStacks {
			return true
		}
	}
	return false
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
		if !h.IsAI && score > bestScore {
			bestScore = score
			mvpID = h.PlayerID
		}
	}
	if mvpID == "" && len(r.Heroes) > 0 {
		mvpID = r.Heroes[0].PlayerID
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

	tacticalMode := "utility_local"
	if r.director != nil && r.ChallengeCardID == "" {
		tacticalMode = r.director.Mode()
	}

	var snapPuzzleID, snapPuzzleTitle, snapPuzzleBanned string
	var snapPuzzleMaxTurns int
	if r.Puzzle != nil {
		snapPuzzleID = r.Puzzle.PuzzleID
		snapPuzzleTitle = r.Puzzle.Title
		snapPuzzleMaxTurns = r.Puzzle.MaxHeroTurns
		snapPuzzleBanned = r.Puzzle.BannedAction
	}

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
		FormationID:       r.Formation.ID,
		FormationName:     r.Formation.Name,
		WeeklyAffixID:     r.WeeklyAffix.ID,
		WeeklyAffixName:   r.WeeklyAffix.Name,
		WeeklyAffixDesc:   r.WeeklyAffix.IncentiveDesc + " / " + r.WeeklyAffix.ChallengeDesc,
		PolarityMode:      r.PolarityMode,
		VowMask:           r.VowMask,
		VowNames:          VowNamesForMask(r.VowMask),
		ChallengeCardID:      r.ChallengeCardID,
		HeroTurnCount:        r.HeroTurnCounter,
		AdRerollUsed:         r.AdRerollUsed,
		AllowSpectateChat:    r.AllowSpectateChat,
		SpectatorCount:       len(r.spectators),
		PuzzleID:             snapPuzzleID,
		PuzzleTitle:          snapPuzzleTitle,
		PuzzleMaxTurns:       snapPuzzleMaxTurns,
		PuzzleBannedAction:   snapPuzzleBanned,
		RewindUsed:           r.RewindUsed,
		CanRewind:            r.Phase == "active" && !r.RewindUsed && r.ChallengeCardID == "" && r.Puzzle == nil && r.lastTurnSnap != nil,
		CurioSchoolSynergies: r.activeCurioSchoolsLocked(),
		TacticalMode:         tacticalMode,
		EnemyDirective:       r.tactics.Directive.SummaryLabel,
		Affixes:              affixes,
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
