package battle

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestV5UtilityAIHumanLikeTacticsAndTauntInvariant(t *testing.T) {
	room, err := NewRoom("bat_v5_utility", CreateRoomRequest{
		RoomCode:        "515151",
		RegionID:        "huliyun",
		DurationMinutes: 3,
		ChallengeCardID: "TJC_det", // deterministic argmax for strict unit assertions
		Players: []RoomPlayerSeed{
			{PlayerID: "p1", Nickname: "小满", SpiritID: "char_001", SpiritLevel: 5},
			{PlayerID: "p2", Nickname: "桃枝(AI)", SpiritID: "char_002", SpiritLevel: 5, IsAI: true},
			{PlayerID: "p3", Nickname: "砚山(AI)", SpiritID: "char_003", SpiritLevel: 5, IsAI: true},
			{PlayerID: "p4", Nickname: "铃溪(AI)", SpiritID: "char_004", SpiritLevel: 5, IsAI: true},
		},
	}, nil)
	if err != nil {
		t.Fatalf("NewRoom v5: %v", err)
	}

	room.mu.Lock()
	dps := room.Heroes[0]
	sup := room.Heroes[1]
	tank := room.Heroes[2]
	healer := room.Heroes[3]
	mob := room.Enemies[0]

	// 1. Smart enemy avoids tank with active Reflect wall and focuses unguarded healer
	tank.ReflectTurns = 2
	tank.TauntTurns = 0
	dps.Guarding = true
	sup.Guarding = true
	healer.Guarding = false
	tgt, taunted := room.pickSmartHeroTargetLocked(mob, false)
	if taunted || tgt == nil || tgt.ActorID != healer.ActorID {
		t.Fatalf("expected smart enemy to focus unguarded healer over reflecting tank, got tgt=%v taunted=%v", tgt, taunted)
	}

	// 2. Hard rule: Tank Taunt MUST override Utility AI target preference 100% of the time!
	tank.TauntTurns = 2
	tgt2, taunted2 := room.pickSmartHeroTargetLocked(mob, true)
	if !taunted2 || tgt2 == nil || tgt2.ActorID != tank.ActorID || tank.TauntTurns != 1 {
		t.Fatalf("Taunt invariant violated: tgt=%v taunted=%v tauntLeft=%d", tgt2, taunted2, tank.TauntTurns)
	}
	tank.TauntTurns = 0
	dps.Guarding = false
	sup.Guarding = false

	// 3. Mob chooses shield_crack against high-shield target
	mob.MobSkillCD = 0
	healer.Shield = 360
	actShield, _ := room.chooseMobActionLocked(mob, healer, false)
	if actShield != "shield_crack" {
		t.Fatalf("expected mob to pick shield_crack against 360-shield hero, got %q", actShield)
	}

	// 4. Escort mob chooses protect_boss when ally Boss is Charging!
	boss := &actorRuntime{
		ActorSnapshot: ActorSnapshot{
			ActorID: "boss_v5", Side: "enemy", SpeciesID: "boss_001", Name: "墨沼魁", Role: "boss",
			HP: 3000, MaxHP: 3000, Alive: true, Charging: true, ChargeSkill: "墨海倾天",
		},
		ATK: 150, DEF: 70, SPD: 100,
	}
	room.Enemies = []*actorRuntime{boss, mob}
	healer.Shield = 0
	mob.MobSkillCD = 0
	actEscort, escortTarget := room.chooseMobActionLocked(mob, healer, false)
	if actEscort != "protect_boss" || escortTarget == nil || escortTarget.ActorID != boss.ActorID {
		t.Fatalf("expected escort mob to protect charging boss, got act=%q target=%v", actEscort, escortTarget)
	}

	// 5. ATB Orb Lookahead: Boss is Charging, char_001 is next on ATB (920), TeamOrbEnergy == 3.
	//    AI companion char_002 MUST conserve orbs via basic instead of burning 2 orbs before char_001 acts!
	dps.ATB = 920
	sup.ATB = 0
	tank.ATB = 200
	healer.ATB = 200
	room.TeamOrbEnergy = 3
	room.PolarityMode = ""
	supAct, _ := room.chooseSmartAutoActionLocked(sup)
	if supAct != "basic" {
		t.Fatalf("expected char_002 AI to conserve orbs via basic for next-ATB char_001 breaker, got %q", supAct)
	}

	// 6. Local Tactical Blackboard adapts to player shield spam -> break_shield directive + readable intents
	room.tactics.PlayerShieldTurns = 3
	boss.Charging = false
	room.refreshLocalDirectiveLocked("turn_cadence", false)
	if room.tactics.Directive.EnemyStrategy != "break_shield" || room.tactics.Directive.SummaryLabel == "" {
		t.Fatalf("expected local blackboard to adapt to break_shield, got %+v", room.tactics.Directive)
	}
	if boss.IntentTag == "" {
		t.Fatalf("expected readable enemy IntentTag to be populated")
	}
	room.mu.Unlock()
}

func TestV5AsyncFreeLLMDirectorNonBlockingEpochGuardAndFallback(t *testing.T) {
	var llmCalls atomic.Int32
	var shouldFail atomic.Bool

	// Mock local Ollama / free OpenAI-compatible server with realistic latency (80ms)
	// and <think> + ```json fenced output common on small free models
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		llmCalls.Add(1)
		time.Sleep(80 * time.Millisecond)
		if shouldFail.Load() {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"free tier rate limited"}`))
			return
		}
		resp := map[string]any{
			"choices": []map[string]any{
				{
					"message": map[string]string{
						"content": "<think>玩家奶妈血满，先压奶妈</think>\n```json\n{\"enemyStrategy\":\"focus_healer\",\"enemyTargetRole\":\"healer\",\"enemyAggression\":0.99,\"allyFocusMode\":\"conserve_orbs\",\"allySaveOrbsForBreak\":true,\"bossCallout\":\"休想回血，先封那铃溪灵脉！\",\"allyCallout\":\"对方冲铃溪来了，留火护阵！\"}\n```",
					},
				},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer mockLLM.Close()

	director := NewOpenAICompatDirector(LLMDirectorConfig{
		EndpointURL: mockLLM.URL,
		Model:       "qwen2.5:3b",
		Timeout:     1500 * time.Millisecond,
		Cooldown:    3000 * time.Millisecond,
	})

	// 1. Non-blocking async flow + strict clamping + callout emission
	room, err := NewRoom("bat_v5_llm", CreateRoomRequest{
		RoomCode:        "525252",
		RegionID:        "huliyun",
		DurationMinutes: 3,
		Players: []RoomPlayerSeed{
			{PlayerID: "p1", Nickname: "小满", SpiritID: "char_001"},
			{PlayerID: "p2", Nickname: "铃溪(AI)", SpiritID: "char_004", IsAI: true},
		},
	}, nil)
	if err != nil {
		t.Fatalf("NewRoom llm: %v", err)
	}
	room.SetStrategicDirector(director)

	t0 := time.Now()
	room.mu.Lock()
	room.maybeTriggerAsyncDirectorLocked("wave_start")
	room.mu.Unlock()
	// Step() must NOT block on the 80ms LLM HTTP round-trip!
	snapImmediate, _ := room.Step(100)
	elapsed := time.Since(t0)
	if elapsed > 60*time.Millisecond {
		t.Fatalf("Step() blocked waiting for LLM HTTP call! elapsed=%v", elapsed)
	}
	if snapImmediate.TacticalMode != "utility_plus_llm" {
		t.Fatalf("expected TacticalMode=utility_plus_llm, got %q", snapImmediate.TacticalMode)
	}

	// Wait for background goroutine to finish and apply directive
	deadline := time.Now().Add(1 * time.Second)
	applied := false
	for time.Now().Before(deadline) {
		room.mu.Lock()
		if room.tactics.Directive.Source == "llm" {
			applied = true
			if room.tactics.Directive.EnemyStrategy != "focus_healer" || room.tactics.Directive.EnemyTargetRole != "healer" {
				t.Fatalf("unexpected llm directive: %+v", room.tactics.Directive)
			}
			// Aggression 0.99 MUST be clamped to <= 0.35 (never breaks combat balance)
			if room.tactics.Directive.EnemyAggression != 0.35 {
				t.Fatalf("expected EnemyAggression clamped to 0.35, got %v", room.tactics.Directive.EnemyAggression)
			}
			room.mu.Unlock()
			break
		}
		room.mu.Unlock()
		time.Sleep(15 * time.Millisecond)
	}
	if !applied {
		t.Fatalf("async LLM directive never arrived")
	}

	// Verify AI callout was pushed to RecentSignals for Unity overhead speech bubble
	snapAfter := room.Snapshot()
	foundCallout := false
	for _, sig := range snapAfter.RecentSignals {
		if sig.SignalCode == "ai_callout" && sig.Label != "" {
			foundCallout = true
			break
		}
	}
	if !foundCallout {
		t.Fatalf("expected LLM bossCallout to be emitted into RecentSignals, got %+v", snapAfter.RecentSignals)
	}

	// 2. Stale-Wave Epoch Guard: if battle moved to Wave 2 while Wave 1 LLM was thinking, MUST discard!
	room.mu.Lock()
	room.Wave = 2
	room.tactics.Directive = TacticalDirective{Wave: 2, Source: "local", EnemyStrategy: "balanced"}
	room.mu.Unlock()
	ok, _ := room.applyAsyncDirective(1, TacticalDirective{EnemyStrategy: "focus_squishy", BossCallout: "过期指令"})
	if ok {
		t.Fatalf("stale Wave-1 LLM directive must be discarded after moving to Wave 2")
	}
	room.mu.Lock()
	if room.tactics.Directive.Source != "local" || room.tactics.Directive.Wave != 2 {
		t.Fatalf("stale directive corrupted Wave-2 state: %+v", room.tactics.Directive)
	}
	room.mu.Unlock()

	// 3. Free-tier HTTP 429 / failure gracefully falls back without stalling or locking DirectorInFlight
	shouldFail.Store(true)
	room.mu.Lock()
	room.tactics.LastDirectorReqMs = 0
	room.tactics.LastDirectorWave = 0
	room.maybeTriggerAsyncDirectorLocked("wave_start")
	room.mu.Unlock()
	time.Sleep(160 * time.Millisecond)
	room.mu.Lock()
	inFlight := room.tactics.DirectorInFlight
	room.mu.Unlock()
	if inFlight {
		t.Fatalf("DirectorInFlight stuck true after LLM 429 error")
	}

	// 4. Challenge Card speedrun rooms MUST NEVER invoke external LLM!
	callsBeforeCard := llmCalls.Load()
	cardRoom, err := NewRoom("bat_v5_card", CreateRoomRequest{
		RoomCode:        "535353",
		RegionID:        "huliyun",
		ChallengeCardID: "TJC_fair",
		Players:         []RoomPlayerSeed{{PlayerID: "p1", SpiritID: "char_001"}},
	}, nil)
	if err != nil {
		t.Fatalf("NewRoom card: %v", err)
	}
	cardRoom.SetStrategicDirector(director)
	cardRoom.mu.Lock()
	cardRoom.maybeTriggerAsyncDirectorLocked("wave_start")
	cardRoom.mu.Unlock()
	time.Sleep(120 * time.Millisecond)
	if llmCalls.Load() != callsBeforeCard {
		t.Fatalf("Challenge Card room invoked external LLM (%d -> %d)", callsBeforeCard, llmCalls.Load())
	}
	if cardRoom.Snapshot().TacticalMode != "utility_local" {
		t.Fatalf("expected Challenge Card room TacticalMode=utility_local, got %q", cardRoom.Snapshot().TacticalMode)
	}
}
