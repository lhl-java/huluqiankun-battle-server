package battle

import (
	"fmt"
	"math"
	"strings"
	"time"
)

const (
	DirectiveTTLMs          = 15000
	AICalloutCooldownMs     = 9000
	DirectorDefaultCooldown = 9000
)

// TacticalDirective is a macro-level strategic plan produced either by the
// local blackboard or asynchronously by an optional free LLM Strategic Director.
// Because it only biases Layer-1 Utility AI weights (never hardcodes raw moves
// or modifies combat stats), it stays 100% safe and valid even if individual
// actor HP/ATB changes while an async LLM call is in flight.
type TacticalDirective struct {
	Wave                 int     `json:"wave"`
	Source               string  `json:"source"` // "local" | "llm"
	EnemyStrategy        string  `json:"enemyStrategy"`
	EnemyTargetRole      string  `json:"enemyTargetRole"`
	EnemyAggression      float64 `json:"enemyAggression"` // clamped [-0.35, +0.35]
	AllyFocusMode        string  `json:"allyFocusMode"`
	AllySaveOrbsForBreak bool    `json:"allySaveOrbsForBreak"`
	BossCallout          string  `json:"bossCallout"`
	AllyCallout          string  `json:"allyCallout"`
	SummaryLabel         string  `json:"summaryLabel"`
	ExpiresAtMs          int64   `json:"expiresAtMs"`
}

type tacticalMemory struct {
	PlayerShieldTurns    int
	PlayerHealTurns      int
	PlayerGuardTurns     int
	PlayerBurstTurns     int
	BossInterruptedCount int
	LastPlayerSignal     string
	LastSignalAtMs       int64
	EnemyFocusActorID    string
	EnemyFocusTurnsLeft  int
	LastCalloutMs        int64
	LastDirectorReqMs    int64
	LastDirectorWave     int
	LastDirectorTurn     int
	DirectorInFlight     bool
	Directive            TacticalDirective
}

type aiCandidate struct {
	Action   string
	TargetID string
	Score    float64
	Reason   string
}

func strategyDisplayLabel(strategy, targetRole string) string {
	switch strategy {
	case "focus_healer":
		return "妖阵动向：锁敌奶脉"
	case "focus_squishy":
		return "妖阵动向：集火残血"
	case "break_shield":
		return "妖阵动向：破盾压制"
	case "protect_boss":
		return "妖阵动向：护主合围"
	default:
		switch targetRole {
		case "healer":
			return "妖阵动向：盯防灵医"
		case "dps":
			return "妖阵动向：压制主攻"
		case "speed_support":
			return "妖阵动向：断敌拉条"
		default:
			return "妖阵动向：灵机应变"
		}
	}
}

func (r *Room) recordHeroActionForTacticsLocked(hero *actorRuntime, action string) {
	if hero == nil || hero.IsAI {
		return
	}
	spec := FindSpirit(hero.SpeciesID)
	switch {
	case action == "guard":
		r.tactics.PlayerGuardTurns++
	case spec.ID == "char_003" && (action == "skill2" || action == "skill3"):
		r.tactics.PlayerShieldTurns++
	case spec.ID == "char_004" && (action == "skill1" || action == "skill3"):
		r.tactics.PlayerHealTurns++
	case action == "skill1" || action == "skill2" || action == "skill3":
		r.tactics.PlayerBurstTurns++
	}
	if r.HeroTurnCounter-r.tactics.LastDirectorTurn >= 5 {
		r.refreshLocalDirectiveLocked("turn_cadence", false)
		r.maybeTriggerAsyncDirectorLocked("turn_cadence")
	}
}

func (r *Room) recordPlayerSignalForTacticsLocked(signalCode string) {
	r.tactics.LastPlayerSignal = signalCode
	r.tactics.LastSignalAtMs = r.ElapsedMs
	if signalCode == "need_shield_heal" {
		r.pushAICalloutLocked("ally", "", "收到信号，稳血补盾先顶住！")
	} else if signalCode == "focus_fire" {
		r.pushAICalloutLocked("ally", "", "明白，全队随你集火！")
	} else if signalCode == "hold_steady" {
		r.pushAICalloutLocked("ally", "", "稳住阵脚，留意妖魁动向！")
	}
}

func (r *Room) activeDirectiveLocked() TacticalDirective {
	d := r.tactics.Directive
	if d.Wave == r.Wave && (d.ExpiresAtMs == 0 || r.ElapsedMs <= d.ExpiresAtMs) && d.EnemyStrategy != "" {
		return d
	}
	r.refreshLocalDirectiveLocked("expired", false)
	return r.tactics.Directive
}

// refreshLocalDirectiveLocked computes a fast, 0ms deterministic macro tactical
// plan from observable player habits (zero cheating, zero network dependency).
func (r *Room) refreshLocalDirectiveLocked(reason string, allowCallout bool) {
	// Never overwrite a fresh live LLM directive during its TTL on the same wave
	cur := r.tactics.Directive
	if cur.Source == "llm" && cur.Wave == r.Wave && cur.ExpiresAtMs > r.ElapsedMs && reason != "wave_start" {
		return
	}

	d := TacticalDirective{
		Wave:          r.Wave,
		Source:        "local",
		EnemyStrategy: "balanced",
		AllyFocusMode: "balanced",
		ExpiresAtMs:   r.ElapsedMs + DirectiveTTLMs,
	}

	var boss *actorRuntime
	for _, e := range r.Enemies {
		if e.Alive && e.SpeciesID == "boss_001" {
			boss = e
			break
		}
	}

	// Inspect live hero composition & current shields/HP
	hasHealer := false
	totalHeroShield := 0
	aliveHeroes := 0
	lowHPHeroes := 0
	for _, h := range r.Heroes {
		if !h.Alive {
			continue
		}
		aliveHeroes++
		totalHeroShield += h.Shield
		if h.Role == "healer" {
			hasHealer = true
		}
		if h.MaxHP > 0 && float64(h.HP)/float64(h.MaxHP) < 0.55 {
			lowHPHeroes++
		}
	}

	// Enemy side adapts to observed player patterns
	switch {
	case boss != nil && (boss.Charging || (boss.MaxHP > 0 && float64(boss.HP)/float64(boss.MaxHP) < 0.50)):
		d.EnemyStrategy = "protect_boss"
		d.EnemyTargetRole = "dps"
		d.EnemyAggression = 0.20
		d.BossCallout = "小的们护住法阵，莫让那剑修断我蓄力！"
	case r.tactics.PlayerShieldTurns >= 2 || (aliveHeroes > 0 && totalHeroShield/aliveHeroes >= 160):
		d.EnemyStrategy = "break_shield"
		d.EnemyTargetRole = "tank"
		d.EnemyAggression = 0.15
		d.BossCallout = "龟缩护盾？且看妖爪碎尔玄罩！"
	case hasHealer && r.tactics.PlayerHealTurns >= 2:
		d.EnemyStrategy = "focus_healer"
		d.EnemyTargetRole = "healer"
		d.EnemyAggression = 0.22
		d.BossCallout = "先断那灵医续命之脉，看你们还如何回血！"
	case lowHPHeroes > 0:
		d.EnemyStrategy = "focus_squishy"
		d.EnemyTargetRole = "dps"
		d.EnemyAggression = 0.25
		d.BossCallout = "已有道童气息不稳，合围收割！"
	default:
		d.EnemyStrategy = "balanced"
		if hasHealer && r.Wave >= 2 {
			d.EnemyTargetRole = "healer"
		} else {
			d.EnemyTargetRole = "dps"
		}
		d.EnemyAggression = 0.05
		if boss != nil {
			d.BossCallout = "列阵迎敌，看这群小道童有何招数！"
		}
	}

	// Ally AI companion macro coordination
	if lowHPHeroes > 0 || r.hasRecentSignalLocked("need_shield_heal", 8000) || r.hasRecentSignalLocked("hold_steady", 8000) {
		d.AllyFocusMode = "stabilize"
		d.AllyCallout = "血线吃紧，先稳血立盾再图反击！"
	} else if boss != nil {
		chargeSoon := boss.Charging || (boss.BossActionCount%3 == 1) || (r.VowMask&4 != 0 && boss.BossActionCount%2 == 1)
		d.AllySaveOrbsForBreak = chargeSoon
		if chargeSoon {
			d.AllyFocusMode = "conserve_orbs"
			d.AllyCallout = "妖魁快蓄力了，省点灵火给主攻打断！"
		} else {
			d.AllyFocusMode = "burst_boss"
			d.AllyCallout = "阵脚稳住了，集中火力压妖魁！"
		}
	} else {
		d.AllyFocusMode = "clear_escorts"
	}

	d.SummaryLabel = strategyDisplayLabel(d.EnemyStrategy, d.EnemyTargetRole)
	r.tactics.Directive = d
	r.tactics.LastDirectorTurn = r.HeroTurnCounter
	r.refreshEnemyIntentsLocked()

	if allowCallout {
		if boss != nil && d.BossCallout != "" {
			r.pushAICalloutLocked("enemy", boss.ActorID, d.BossCallout)
		} else if d.AllyCallout != "" {
			r.pushAICalloutLocked("ally", "", d.AllyCallout)
		}
	}
}

func (r *Room) hasRecentSignalLocked(code string, windowMs int64) bool {
	return r.tactics.LastPlayerSignal == code && r.ElapsedMs-r.tactics.LastSignalAtMs <= windowMs
}

func (r *Room) pushAICalloutLocked(side, actorID, text string) {
	text = sanitizeCalloutText(text)
	if text == "" {
		return
	}
	if r.tactics.LastCalloutMs > 0 && r.ElapsedMs-r.tactics.LastCalloutMs < AICalloutCooldownMs {
		return
	}
	var speakerID, speakerName string
	if side == "enemy" {
		for _, e := range r.Enemies {
			if e.Alive && (actorID == "" || e.ActorID == actorID) {
				speakerID = e.ActorID
				speakerName = e.Name
				if e.SpeciesID == "boss_001" {
					break
				}
			}
		}
	} else {
		for _, h := range r.Heroes {
			if h.Alive && h.IsAI && (actorID == "" || h.ActorID == actorID) {
				speakerID = h.PlayerID
				speakerName = h.Name
				break
			}
		}
	}
	if speakerID == "" {
		return
	}
	r.tactics.LastCalloutMs = r.ElapsedMs
	r.EventSeq++
	r.RecentSignals = append(r.RecentSignals, QuickSignalEvent{
		Seq:         r.EventSeq,
		PlayerID:    speakerID,
		Nickname:    speakerName,
		SignalCode:  "ai_callout",
		Label:       text,
		TimestampMs: time.Now().UnixMilli(),
	})
	if len(r.RecentSignals) > MaxRecentSignals {
		r.RecentSignals = r.RecentSignals[len(r.RecentSignals)-MaxRecentSignals:]
	}
}

// chooseBestCandidateLocked selects the highest-scoring action; outside Challenge
// Card speedrun rooms, close near-ties (within 6 pts and non-emergency) use
// weighted top-2 sampling so AI feels organic rather than rigidly scripted.
func (r *Room) chooseBestCandidateLocked(cands []aiCandidate) aiCandidate {
	if len(cands) == 0 {
		return aiCandidate{Action: "basic"}
	}
	bestIdx := 0
	secondIdx := -1
	for i := 1; i < len(cands); i++ {
		if cands[i].Score > cands[bestIdx].Score {
			secondIdx = bestIdx
			bestIdx = i
		} else if secondIdx < 0 || cands[i].Score > cands[secondIdx].Score {
			secondIdx = i
		}
	}
	best := cands[bestIdx]
	// Challenge Card rooms stay 100% deterministic for fair speedrun rankings
	if r.ChallengeCardID != "" || secondIdx < 0 || best.Score >= 135 {
		return best
	}
	second := cands[secondIdx]
	gap := best.Score - second.Score
	if gap <= 6.0 && second.Score > 0 {
		// Softmax-like probability (~70/30 on tight ties)
		pSecond := 0.30 * (1.0 - gap/8.0)
		if r.rng.Float64() < pSecond {
			return second
		}
	}
	return best
}

// computeHumanTurnDelayMsLocked gives AI companions subtle, human-like pacing
// (still fast enough to keep battle snappy and deterministic on Challenge Cards).
func (r *Room) computeHumanTurnDelayMsLocked(hero *actorRuntime) int64 {
	if r.ChallengeCardID != "" || (!hero.IsAI && hero.AutoPlay) {
		return AutoTurnDelayMs
	}
	base := int64(230)
	if r.findChargingEnemyLocked() != nil {
		base = 340
	} else if lowest := r.pickLowestHPAllyLocked(); lowest != nil && lowest.MaxHP > 0 && float64(lowest.HP)/float64(lowest.MaxHP) < 0.45 {
		base = 310
	}
	return base + int64(r.rng.Intn(110))
}

// nextReadyHeroLocked looks ahead on the ATB gauge to coordinate shared TeamOrbEnergy
// (e.g., saving 3 orbs when char_001 is about to act against a charging Boss!).
func (r *Room) nextReadyHeroLocked(excludeActorID string) *actorRuntime {
	var best *actorRuntime
	for _, h := range r.Heroes {
		if !h.Alive || h.Stunned || h.ActorID == excludeActorID {
			continue
		}
		if best == nil || h.ATB > best.ATB {
			best = h
		}
	}
	return best
}

// chooseSmartAutoActionLocked implements Layer-1 Utility AI for AI companions
// and auto-play heroes, reading live battlefield facts + ATB orb lookahead +
// player quick signals + active macro TacticalDirective.
func (r *Room) chooseSmartAutoActionLocked(hero *actorRuntime) (string, string) {
	spec := FindSpirit(hero.SpeciesID)
	dir := r.activeDirectiveLocked()
	chargingBoss := r.findChargingEnemyLocked()
	claimed := r.pickEnemyLocked(r.ClaimedTargetID)
	if claimed == nil {
		claimed = r.pickPriorityEnemyLocked()
	}
	defaultEnemyID := ""
	if claimed != nil {
		defaultEnemyID = claimed.ActorID
	}

	// Lookahead: should this hero conserve orbs so char_001 can break a charging Boss next turn?
	saveOrbsForBreaker := false
	if spec.ID != "char_001" && (chargingBoss != nil || dir.AllySaveOrbsForBreak) {
		if nextHero := r.nextReadyHeroLocked(hero.ActorID); nextHero != nil && nextHero.SpeciesID == "char_001" && nextHero.ATB >= 550 {
			if r.TeamOrbEnergy <= 4 {
				saveOrbsForBreaker = true
			}
		}
	}
	needSaveAlert := r.hasRecentSignalLocked("need_shield_heal", 8000)
	holdSteadyAlert := r.hasRecentSignalLocked("hold_steady", 8000)

	stanceDefBonus := 0.0
	stanceOffBonus := 0.0
	if hero.AIStance == "defensive" {
		stanceDefBonus = 24.0
		stanceOffBonus = -10.0
	} else if hero.AIStance == "aggressive" {
		stanceDefBonus = -18.0
		stanceOffBonus = 18.0
	}
	if needSaveAlert || holdSteadyAlert || dir.AllyFocusMode == "stabilize" {
		stanceDefBonus += 18.0
	}

	cands := make([]aiCandidate, 0, 8)
	// Baseline basic attack is always legal and generates +1 orb
	basicScore := 38.0 + stanceOffBonus*0.3
	if r.PolarityMode == "blade_edge" {
		basicScore += 22.0
		if r.TeamOrbEnergy <= 2 {
			basicScore += 20.0
		}
	}
	if saveOrbsForBreaker {
		basicScore += 32.0 // deliberately preserve shared orbs for breaker!
	}
	if claimed != nil && claimed.HP+claimed.Shield <= int(float64(hero.ATK)*1.05) {
		basicScore += 36.0 // clean lethal kill without wasting orbs
	}
	basicTarget := defaultEnemyID
	if chargingBoss != nil {
		basicTarget = chargingBoss.ActorID
	}
	cands = append(cands, aiCandidate{Action: "basic", TargetID: basicTarget, Score: basicScore, Reason: "orb_or_finish"})

	// Guard candidate (especially valuable against Boss charge or low HP)
	guardScore := 14.0 + stanceDefBonus*0.5
	if chargingBoss != nil {
		guardScore += 30.0
		if hero.MaxHP > 0 && float64(hero.HP)/float64(hero.MaxHP) < 0.55 {
			guardScore += 26.0
		}
	}
	if hero.ActorID == r.tactics.EnemyFocusActorID && hero.Shield < 120 {
		guardScore += 22.0
	}
	if spec.ID == "char_003" && hero.AIStance == "defensive" && r.TeamOrbEnergy < r.effectiveSkillCostLocked(hero, spec.Skill2Cost) {
		guardScore += 30.0
	}
	cands = append(cands, aiCandidate{Action: "guard", TargetID: "", Score: guardScore, Reason: "mitigate"})

	orbPenalty := func(cost int) float64 {
		eff := r.effectiveSkillCostLocked(hero, cost)
		if !saveOrbsForBreaker || eff <= 0 {
			return 0
		}
		if r.TeamOrbEnergy-eff < 3 {
			return -42.0
		}
		return -12.0
	}

	switch spec.ID {
	case "char_001": // 剑灵主攻：破甲打断 + 叠破绽 + AOE 收割
		if r.canAffordSkillLocked(hero, spec.Skill3Cost) {
			if chargingBoss != nil {
				cands = append(cands, aiCandidate{
					Action: "skill3", TargetID: chargingBoss.ActorID,
					Score: 175.0, Reason: "interrupt_boss_charge",
				})
			} else if shielded := r.pickEnemyByPolicyLocked("", "highest_shield_enemy"); shielded != nil && shielded.Shield > 0 {
				sc := 84.0 + stanceOffBonus + math.Min(35.0, float64(shielded.Shield)/12.0)
				if r.hasCurioLocked("curio_break_tide") {
					sc += 24.0
				}
				cands = append(cands, aiCandidate{Action: "skill3", TargetID: shielded.ActorID, Score: sc, Reason: "shield_break"})
			}
		}
		if r.canAffordSkillLocked(hero, spec.Skill2Cost) && r.aliveEnemyCountLocked() >= 2 {
			sc := 58.0 + stanceOffBonus + float64(r.aliveEnemyCountLocked())*8.0
			if r.hasAnyVulnerableEnemyLocked(2) {
				sc += 28.0
			}
			if dir.AllyFocusMode == "clear_escorts" {
				sc += 14.0
			}
			cands = append(cands, aiCandidate{Action: "skill2", TargetID: "", Score: sc, Reason: "vuln_aoe"})
		}
		if r.canAffordSkillLocked(hero, spec.Skill1Cost) && claimed != nil {
			tgt := claimed
			if dir.AllyFocusMode == "burst_boss" {
				for _, e := range r.Enemies {
					if e.Alive && e.SpeciesID == "boss_001" {
						tgt = e
						break
					}
				}
			}
			sc := 76.0 + stanceOffBonus
			if tgt.VulnerableStacks == 4 && r.hasCurioLocked("curio_vuln_detonate") {
				sc += 34.0 // push to 5 stacks to detonate!
			}
			if tgt.HP+tgt.Shield <= int(float64(hero.ATK)*1.95) {
				sc += 24.0
			}
			cands = append(cands, aiCandidate{Action: "skill1", TargetID: tgt.ActorID, Score: sc, Reason: "single_burst"})
		}

	case "char_002": // 速辅：群体解控 + 叠破绽 + 蚀劲拉条
		if r.anyAllyDebuffedLocked() && r.canAffordSkillLocked(hero, spec.Skill2Cost) {
			cands = append(cands, aiCandidate{
				Action: "skill2", TargetID: "",
				Score: 145.0 + stanceDefBonus*0.4, Reason: "cleanse_team",
			})
		}
		if r.canAffordSkillLocked(hero, spec.Skill1Cost) {
			sc := 68.0 + stanceOffBonus*0.5 + orbPenalty(spec.Skill1Cost)
			if !r.hasAnyVulnerableEnemyLocked(1) {
				sc += 24.0
			}
			if r.aliveEnemyCountLocked() >= 2 {
				sc += 10.0
			}
			cands = append(cands, aiCandidate{Action: "skill1", TargetID: "", Score: sc, Reason: "apply_vuln"})
		}
		if r.canAffordSkillLocked(hero, spec.Skill3Cost) {
			tgt := r.pickEnemyByPolicyLocked(defaultEnemyID, "highest_atk_enemy")
			if chargingBoss != nil {
				tgt = chargingBoss
			}
			if tgt != nil {
				sc := 66.0 + stanceDefBonus*0.3 + orbPenalty(spec.Skill3Cost)
				if tgt.WeakenTurns == 0 {
					sc += 18.0
				}
				if lowest := r.pickLowestHPAllyLocked(); lowest != nil && lowest.MaxHP > 0 && float64(lowest.HP)/float64(lowest.MaxHP) < 0.65 {
					sc += 14.0 // ATB pull saves low ally
				}
				cands = append(cands, aiCandidate{Action: "skill3", TargetID: tgt.ActorID, Score: sc, Reason: "weaken_and_pull"})
			}
		}

	case "char_003": // 护阵坦：嘲讽保脆皮 + 群盾抗蓄力 + 反震壁
		if r.canAffordSkillLocked(hero, spec.Skill2Cost) {
			sc := 58.0 + stanceDefBonus + orbPenalty(spec.Skill2Cost)
			if chargingBoss != nil {
				sc += 78.0 // high priority team shield before Boss blast!
			}
			if hero.Shield < 150 {
				sc += 22.0
			}
			if r.hasCurioLocked("curio_shield_blade") {
				sc += 20.0 // shielding triggers DPS follow-up!
			}
			if r.tactics.EnemyFocusActorID != "" && r.tactics.EnemyFocusActorID != hero.ActorID {
				sc += 14.0
			}
			cands = append(cands, aiCandidate{Action: "skill2", TargetID: "", Score: sc, Reason: "team_shield"})
		}
		if r.canAffordSkillLocked(hero, spec.Skill3Cost) {
			sc := 64.0 + stanceDefBonus*0.5 + orbPenalty(spec.Skill3Cost)
			if hero.ReflectTurns == 0 {
				sc += 24.0
			} else {
				sc -= 36.0
			}
			if r.hasCurioLocked("curio_guard_counter_burst") {
				sc += 14.0
			}
			cands = append(cands, aiCandidate{Action: "skill3", TargetID: "", Score: sc, Reason: "reflect_wall"})
		}
		if r.canAffordSkillLocked(hero, spec.Skill1Cost) {
			tgt := r.pickEnemyByPolicyLocked(defaultEnemyID, "highest_atk_enemy")
			if chargingBoss != nil {
				tgt = chargingBoss
			}
			if tgt != nil {
				sc := 62.0 + stanceOffBonus*0.8 + orbPenalty(spec.Skill1Cost)
				if hero.TauntTurns == 0 {
					sc += 22.0
				}
				if chargingBoss != nil && !chargingBoss.ChargeSuppressed {
					sc += 38.0 // suppresses 30% Boss charge power!
				}
				cands = append(cands, aiCandidate{Action: "skill1", TargetID: tgt.ActorID, Score: sc, Reason: "taunt_suppress"})
			}
		}

	case "char_004": // 灵医：连续血线评估 + 生生不息印防猝死 + 解控
		lowest := r.pickLowestHPAllyLocked()
		hpRatio := 1.0
		if lowest != nil && lowest.MaxHP > 0 {
			hpRatio = float64(lowest.HP) / float64(lowest.MaxHP)
		}
		reviveThresh := 0.38
		healThresh := 0.68
		if hero.AIStance == "defensive" {
			reviveThresh = 0.52
			healThresh = 0.84
		} else if hero.AIStance == "aggressive" {
			reviveThresh = 0.25
			healThresh = 0.45
		}
		if r.VowMask&1 == 0 { // vow_no_heal disables healing skills
			if lowest != nil && r.canAffordSkillLocked(hero, spec.Skill1Cost) {
				sc := 20.0 + (1.0-hpRatio)*125.0 + stanceDefBonus*0.9 + orbPenalty(spec.Skill1Cost)*0.4
				if hpRatio < healThresh {
					sc += 42.0
				}
				if lowest.ActorID == r.tactics.EnemyFocusActorID {
					sc += 18.0
				}
				cands = append(cands, aiCandidate{Action: "skill1", TargetID: lowest.ActorID, Score: sc, Reason: "heal_ally"})
			}
		}
		if lowest != nil && !lowest.ReviveMark && r.canAffordSkillLocked(hero, spec.Skill3Cost) {
			sc := 34.0 + (1.0-hpRatio)*110.0 + stanceDefBonus*0.6 + orbPenalty(spec.Skill3Cost)*0.5
			if hpRatio < reviveThresh {
				sc += 72.0 // emergency anti-lethal mark!
			} else if chargingBoss != nil && hpRatio < 0.72 {
				sc += 38.0
			} else if hero.AIStance == "defensive" && hpRatio < healThresh && hpRatio >= reviveThresh {
				// Defensive stance prefers direct top-up heal when HP is moderate (e.g. 75%)
				sc -= 26.0
			}
			cands = append(cands, aiCandidate{Action: "skill3", TargetID: lowest.ActorID, Score: sc, Reason: "revive_mark"})
		}
		if r.anyAllyDebuffedLocked() && r.canAffordSkillLocked(hero, spec.Skill2Cost) {
			cands = append(cands, aiCandidate{
				Action: "skill2", TargetID: "",
				Score: 140.0 + stanceDefBonus*0.4, Reason: "cleanse_team",
			})
		}
	}

	best := r.chooseBestCandidateLocked(cands)
	return best.Action, best.TargetID
}

// scoreEnemyTargetLocked evaluates how attractive a hero target is to a human-like
// enemy squad (never overrides Tank Taunt, which is enforced as a hard rule).
func (r *Room) scoreEnemyTargetLocked(enemy, hero *actorRuntime, dir TacticalDirective) float64 {
	if hero == nil || !hero.Alive {
		return -999
	}
	hpRatio := 1.0
	if hero.MaxHP > 0 {
		hpRatio = float64(hero.HP) / float64(hero.MaxHP)
	}
	sc := 40.0

	// Natural PvP-like target priority
	switch hero.Role {
	case "healer":
		sc += 24.0
	case "dps":
		sc += 20.0
	case "speed_support":
		sc += 16.0
	case "tank":
		sc += 6.0
	}

	// Opportunistic kill-shot / low-HP pressure
	estDmg := float64(enemy.ATK) * 1.15
	if float64(hero.HP+hero.Shield) <= estDmg {
		if hero.ReviveMark {
			sc += 14.0 // reluctant to pop ReviveMark if better target exists
		} else {
			sc += 46.0
		}
	} else {
		sc += (1.0 - hpRatio) * 30.0
	}

	// Smart avoidance of active Reflect wall or Guarding target (unless forced by Taunt!)
	if hero.ReflectTurns > 0 {
		sc -= 42.0
	}
	if hero.Guarding {
		sc -= 26.0
	}

	// Squad focus-fire memory
	if hero.ActorID == r.tactics.EnemyFocusActorID && r.tactics.EnemyFocusTurnsLeft > 0 {
		sc += 18.0
	}

	// Macro directive alignment (from local blackboard or async free LLM)
	if dir.EnemyTargetRole != "" && hero.Role == dir.EnemyTargetRole {
		sc += 26.0
	}
	if dir.EnemyStrategy == "break_shield" && hero.Shield >= 120 {
		sc += 24.0
	} else if dir.EnemyStrategy == "focus_healer" && hero.Role == "healer" {
		sc += 22.0
	} else if dir.EnemyStrategy == "focus_squishy" && hpRatio < 0.60 {
		sc += 20.0
	}
	sc += dir.EnemyAggression * 20.0
	return sc
}

// pickSmartHeroTargetLocked replaces dumb uniform-random targeting with Utility AI
// while keeping Tank TauntTurns 100% authoritative and unbreakable.
func (r *Room) pickSmartHeroTargetLocked(enemy *actorRuntime, consumeTaunt bool) (*actorRuntime, bool) {
	return r.pickSmartHeroTargetWithDirectiveLocked(enemy, r.activeDirectiveLocked(), consumeTaunt)
}

func (r *Room) pickSmartHeroTargetWithDirectiveLocked(enemy *actorRuntime, dir TacticalDirective, consumeTaunt bool) (*actorRuntime, bool) {
	// Hard rule: Taunt ALWAYS redirects single-target pressure to the Tank
	for _, h := range r.Heroes {
		if h.Alive && h.TauntTurns > 0 {
			if consumeTaunt {
				h.TauntTurns--
			}
			return h, true
		}
	}
	cands := make([]aiCandidate, 0, len(r.Heroes))
	for _, h := range r.Heroes {
		if !h.Alive {
			continue
		}
		cands = append(cands, aiCandidate{
			Action:   "target",
			TargetID: h.ActorID,
			Score:    r.scoreEnemyTargetLocked(enemy, h, dir),
		})
	}
	if len(cands) == 0 {
		return nil, false
	}
	chosen := r.chooseBestCandidateLocked(cands)
	target := r.findHeroByActorLocked(chosen.TargetID)
	if target != nil && consumeTaunt {
		if r.tactics.EnemyFocusActorID != target.ActorID {
			r.tactics.EnemyFocusActorID = target.ActorID
			r.tactics.EnemyFocusTurnsLeft = 2
		} else if r.tactics.EnemyFocusTurnsLeft > 0 {
			r.tactics.EnemyFocusTurnsLeft--
		}
	}
	return target, false
}

// chooseMobActionLocked picks among 4 tactical mob moves (basic, shield_crack,
// disrupt, protect_boss) using Utility AI so regular waves feel smart & varied.
func (r *Room) chooseMobActionLocked(mob, target *actorRuntime, taunted bool) (string, *actorRuntime) {
	dir := r.activeDirectiveLocked()
	cands := make([]aiCandidate, 0, 4)

	basicScore := 56.0
	if target != nil && float64(target.HP+target.Shield) <= float64(mob.ATK)*1.1 {
		basicScore += 36.0 // clean finisher
	}
	cands = append(cands, aiCandidate{Action: "basic", Score: basicScore})

	if mob.MobSkillCD <= 0 {
		// 1. Shield-crack against shielded hero
		if target != nil && target.Shield >= 100 {
			sc := 68.0 + math.Min(32.0, float64(target.Shield)/10.0)
			if dir.EnemyStrategy == "break_shield" {
				sc += 22.0
			}
			cands = append(cands, aiCandidate{Action: "shield_crack", Score: sc})
		}

		// 2. Tempo disruption against high-ATB healer/support (unless forced on tank with low ATB)
		if target != nil && target.DebuffTurns == 0 && (target.Role == "healer" || target.Role == "speed_support" || target.ATB >= 550) {
			sc := 64.0
			if target.Role == "healer" {
				sc += 16.0
			}
			if !taunted && target.ATB >= 650 {
				sc += 14.0
			}
			if dir.EnemyStrategy == "focus_healer" {
				sc += 16.0
			}
			cands = append(cands, aiCandidate{Action: "disrupt", Score: sc})
		}

		// 3. Escort shields charging or injured Boss
		var allyBoss *actorRuntime
		for _, e := range r.Enemies {
			if e.Alive && e.SpeciesID == "boss_001" {
				allyBoss = e
				break
			}
		}
		if allyBoss != nil && (allyBoss.Charging || (allyBoss.MaxHP > 0 && float64(allyBoss.HP)/float64(allyBoss.MaxHP) < 0.55)) {
			sc := 74.0
			if allyBoss.Charging {
				sc += 24.0
			}
			if dir.EnemyStrategy == "protect_boss" {
				sc += 20.0
			}
			cands = append(cands, aiCandidate{Action: "protect_boss", TargetID: allyBoss.ActorID, Score: sc})
		}
	}

	best := r.chooseBestCandidateLocked(cands)
	if best.Action == "protect_boss" {
		for _, e := range r.Enemies {
			if e.Alive && e.ActorID == best.TargetID {
				return best.Action, e
			}
		}
	}
	return best.Action, target
}

// chooseBossNonChargeActionLocked picks between Ink AOE and Focused Strike based
// on live hero states & tactical directive instead of repeating the same skill.
func (r *Room) chooseBossNonChargeActionLocked(boss, target *actorRuntime, taunted bool) string {
	dir := r.activeDirectiveLocked()
	aliveCount := 0
	undebuffedCount := 0
	shieldedCount := 0
	for _, h := range r.Heroes {
		if !h.Alive {
			continue
		}
		aliveCount++
		if h.DebuffTurns == 0 {
			undebuffedCount++
		}
		if h.Shield >= 120 {
			shieldedCount++
		}
	}

	aoeScore := 62.0 + float64(undebuffedCount)*9.0
	if aliveCount >= 3 {
		aoeScore += 12.0
	}
	if taunted || shieldedCount >= 2 {
		aoeScore += 16.0 // bypass single-target taunt / pressure full squad
	}

	strikeScore := 56.0
	if target != nil {
		if !taunted && !target.Guarding && target.ReflectTurns == 0 {
			strikeScore += 22.0
		}
		if target.MaxHP > 0 && float64(target.HP)/float64(target.MaxHP) < 0.55 {
			strikeScore += 24.0
		}
		if target.Role == "healer" && dir.EnemyStrategy == "focus_healer" {
			strikeScore += 20.0
		}
		if dir.EnemyStrategy == "focus_squishy" {
			strikeScore += 18.0
		}
	}

	chosen := r.chooseBestCandidateLocked([]aiCandidate{
		{Action: "ink_aoe", Score: aoeScore},
		{Action: "focused_strike", Score: strikeScore},
	})
	return chosen.Action
}

// refreshEnemyIntentsLocked sets short player-readable intent tags on every
// living enemy so players can read enemy mind-games and counter-play them.
func (r *Room) refreshEnemyIntentsLocked() {
	dir := r.tactics.Directive
	for _, e := range r.Enemies {
		if !e.Alive {
			e.IntentTag = ""
			continue
		}
		if e.Charging {
			e.IntentTag = fmt.Sprintf("蓄力:%s", e.ChargeSkill)
			continue
		}
		if e.SpeciesID == "boss_001" {
			switch dir.EnemyStrategy {
			case "focus_healer":
				e.IntentTag = "盯防灵医"
			case "break_shield":
				e.IntentTag = "蓄谋破盾"
			case "focus_squishy":
				e.IntentTag = "墨刃点杀"
			case "protect_boss":
				e.IntentTag = "呼卫合阵"
			default:
				e.IntentTag = "察势伺机"
			}
			continue
		}
		// Mob intent preview
		if target, _ := r.pickSmartHeroTargetWithDirectiveLocked(e, dir, false); target != nil {
			if e.MobSkillCD <= 0 && target.Shield >= 120 {
				e.IntentTag = "蓄爪破盾"
			} else if dir.EnemyStrategy == "protect_boss" {
				e.IntentTag = "伺机护主"
			} else {
				e.IntentTag = "盯防·" + target.Name
			}
		} else {
			e.IntentTag = "伺机扑击"
		}
	}
}

func sanitizeCalloutText(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "\r", ""), "\n", " "))
	runes := []rune(s)
	if len(runes) > 28 {
		return string(runes[:28])
	}
	return s
}
