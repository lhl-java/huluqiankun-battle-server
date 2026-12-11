package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"runtime"
	"sort"
	"sync"

	"github.com/lhl-java/huluqiankun-battle-server/internal/battle"
)

type runSpec struct {
	idx             int
	regionID        string
	regionIdx       int
	partySize       int
	leadSpiritID    string
	formationID     string
	preferredSchool string
	durationMinutes int
	vowMask         int
	weeklyAffixID   string
}

type runResult struct {
	spec              runSpec
	victory           bool
	stalled           bool
	noDown            bool
	heroTurns         int
	wavesCleared      int
	durationMs        int64
	shards            int
	coins             int
	passXP            int
	visualCombatBonus int
}

type bucketAgg struct {
	Key            string  `json:"key"`
	Runs           int     `json:"runs"`
	Wins           int     `json:"wins"`
	Stalls         int     `json:"stalls"`
	NoDownWins     int     `json:"noDownWins"`
	WinRatePct     float64 `json:"winRatePct"`
	NoDownRatePct  float64 `json:"noDownRatePct"`
	AvgHeroTurns   float64 `json:"avgHeroTurns"`
	P50HeroTurns   int     `json:"p50HeroTurns"`
	P95HeroTurns   int     `json:"p95HeroTurns"`
	AvgDurationSec float64 `json:"avgDurationSec"`
	AvgShards      float64 `json:"avgShards"`
	AvgCoins       float64 `json:"avgCoins"`
	AvgPassXP      float64 `json:"avgPassXp"`
}

type summaryOutput struct {
	TotalRuns         int         `json:"totalRuns"`
	BaselineRuns      int         `json:"baselineRuns"`
	VowRuns           int         `json:"vowRuns"`
	TotalStalls       int         `json:"totalStalls"`
	NonZeroP2WViol    int         `json:"nonZeroP2wViolations"`
	BaselineWinRate   float64     `json:"baselineWinRatePct"`
	BaselineAvgTurns  float64     `json:"baselineAvgHeroTurns"`
	BaselineAvgSec    float64     `json:"baselineAvgDurationSec"`
	ByRegion          []bucketAgg `json:"byRegion"`
	ByPartySize       []bucketAgg `json:"byPartySize"`
	ByLeadSpirit      []bucketAgg `json:"byLeadSpirit"`
	ByFormation       []bucketAgg `json:"byFormation"`
	ByCurioSchool     []bucketAgg `json:"byCurioSchool"`
	ByDuration        []bucketAgg `json:"byDuration"`
	ByVowMask         []bucketAgg `json:"byVowMask"`
}

func runSingle(spec runSpec) runResult {
	allSpirits := []string{"char_001", "char_002", "char_003", "char_004"}
	party := make([]string, 0, spec.partySize)
	party = append(party, spec.leadSpiritID)
	for _, s := range allSpirits {
		if len(party) >= spec.partySize {
			break
		}
		if s != spec.leadSpiritID {
			party = append(party, s)
		}
	}
	for len(party) < spec.partySize {
		party = append(party, spec.leadSpiritID)
	}

	spiritLevel := 5 + spec.regionIdx*2
	if spiritLevel > 20 {
		spiritLevel = 20
	}

	players := make([]battle.RoomPlayerSeed, 0, spec.partySize)
	for i, sid := range party {
		players = append(players, battle.RoomPlayerSeed{
			PlayerID:    fmt.Sprintf("sim_%d_%d", spec.idx, i),
			Nickname:    fmt.Sprintf("道友%d", i+1),
			SpiritID:    sid,
			SpiritLevel: spiritLevel,
			IsAI:        i > 0,
		})
	}

	room, err := battle.NewRoom(fmt.Sprintf("sim_bat_%d", spec.idx), battle.CreateRoomRequest{
		RoomCode:          fmt.Sprintf("S%05d", spec.idx%100000),
		RegionID:          spec.regionID,
		DurationMinutes:   spec.durationMinutes,
		FormationID:       spec.formationID,
		WeeklyAffixID:     spec.weeklyAffixID,
		VowMask:           spec.vowMask,
		SharedVisualTheme: "room_spring_fortune",
		SharedVisualOwner: players[0].PlayerID,
		Players:           players,
	}, nil)
	if err != nil {
		return runResult{spec: spec, stalled: true}
	}
	_, _, _ = room.HandleCommand(players[0].PlayerID, battle.ClientCommand{Type: "toggle_auto"})

	var settlement *battle.SettlementPayload
	for step := 0; step < 1600 && settlement == nil; step++ {
		snap, s := room.Step(200)
		if s != nil {
			settlement = s
			break
		}
		if snap.Phase == "curio_vote" && len(snap.CurioOptions) > 0 {
			pickID := snap.CurioOptions[0].ID
			for _, opt := range snap.CurioOptions {
				if opt.School == spec.preferredSchool {
					pickID = opt.ID
					break
				}
			}
			_, _, _ = room.HandleCommand(players[0].PlayerID, battle.ClientCommand{
				Type:    "curio_vote",
				CurioID: pickID,
			})
		} else if snap.Resonance >= battle.MaxResonance && (spec.vowMask&2) == 0 {
			_, settlement, _ = room.HandleCommand(players[0].PlayerID, battle.ClientCommand{Type: "resonance"})
		}
	}

	if settlement == nil {
		return runResult{spec: spec, stalled: true}
	}
	return runResult{
		spec:              spec,
		victory:           settlement.Result == "victory" || settlement.Result == "extracted",
		noDown:            settlement.NoDownClear,
		heroTurns:         settlement.TotalHeroTurns,
		wavesCleared:      settlement.WavesCleared,
		durationMs:        settlement.DurationMs,
		shards:            settlement.SpiritShards,
		coins:             settlement.CosmeticCoins,
		passXP:            settlement.PassXP,
		visualCombatBonus: settlement.VisualCombatBonus,
	}
}

func aggregate(items []runResult, keyFn func(runResult) string) []bucketAgg {
	groups := make(map[string][]runResult)
	for _, r := range items {
		k := keyFn(r)
		groups[k] = append(groups[k], r)
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	out := make([]bucketAgg, 0, len(keys))
	for _, k := range keys {
		list := groups[k]
		n := len(list)
		wins, stalls, noDown := 0, 0, 0
		sumTurns, sumShards, sumCoins, sumXP := 0, 0, 0, 0
		var sumDurMs int64
		turns := make([]int, 0, n)
		for _, r := range list {
			if r.victory {
				wins++
				if r.noDown {
					noDown++
				}
			}
			if r.stalled {
				stalls++
			}
			sumTurns += r.heroTurns
			sumDurMs += r.durationMs
			sumShards += r.shards
			sumCoins += r.coins
			sumXP += r.passXP
			turns = append(turns, r.heroTurns)
		}
		sort.Ints(turns)
		p50 := turns[len(turns)/2]
		p95Idx := int(float64(len(turns)-1) * 0.95)
		p95 := turns[p95Idx]
		out = append(out, bucketAgg{
			Key:            k,
			Runs:           n,
			Wins:           wins,
			Stalls:         stalls,
			NoDownWins:     noDown,
			WinRatePct:     float64(wins) * 100.0 / float64(n),
			NoDownRatePct:  float64(noDown) * 100.0 / float64(n),
			AvgHeroTurns:   float64(sumTurns) / float64(n),
			P50HeroTurns:   p50,
			P95HeroTurns:   p95,
			AvgDurationSec: float64(sumDurMs) / float64(n) / 1000.0,
			AvgShards:      float64(sumShards) / float64(n),
			AvgCoins:       float64(sumCoins) / float64(n),
			AvgPassXP:      float64(sumXP) / float64(n),
		})
	}
	return out
}

func main() {
	runs := flag.Int("runs", 10000, "total simulated battles")
	seed := flag.Int64("seed", 20261210, "deterministic schedule seed")
	workers := flag.Int("workers", runtime.NumCPU(), "parallel worker goroutines")
	flag.Parse()

	if *runs < 100 {
		*runs = 100
	}
	if *workers < 1 {
		*workers = 1
	}

	rng := rand.New(rand.NewSource(*seed))
	spirits := []string{"char_001", "char_002", "char_003", "char_004"}
	schools := []string{"sword_break", "bastion_counter", "harmony_surge"}
	durations := []int{3, 6}
	vowMasks := []int{1, 2, 4, 8, 15}

	specs := make([]runSpec, *runs)
	baselineCount := (*runs * 3) / 4
	for i := 0; i < *runs; i++ {
		rIdx := i % len(battle.RegionCatalog)
		reg := battle.RegionCatalog[rIdx]
		partySize := (i / len(battle.RegionCatalog))%5 + 1
		spirit := spirits[rng.Intn(len(spirits))]
		form := battle.FormationCatalog[rng.Intn(len(battle.FormationCatalog))].ID
		school := schools[rng.Intn(len(schools))]
		dur := durations[rng.Intn(len(durations))]
		weekly := battle.WeeklyWuXingCatalog[rng.Intn(len(battle.WeeklyWuXingCatalog))].ID
		vow := 0
		if i >= baselineCount {
			vow = vowMasks[(i-baselineCount)%len(vowMasks)]
		}
		specs[i] = runSpec{
			idx:             i,
			regionID:        reg.ID,
			regionIdx:       rIdx,
			partySize:       partySize,
			leadSpiritID:    spirit,
			formationID:     form,
			preferredSchool: school,
			durationMinutes: dur,
			vowMask:         vow,
			weeklyAffixID:   weekly,
		}
	}

	results := make([]runResult, *runs)
	jobs := make(chan int, *workers*4)
	var wg sync.WaitGroup
	for w := 0; w < *workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				results[idx] = runSingle(specs[idx])
			}
		}()
	}
	for i := 0; i < *runs; i++ {
		jobs <- i
	}
	close(jobs)
	wg.Wait()

	baseline := make([]runResult, 0, baselineCount)
	vowRes := make([]runResult, 0, *runs-baselineCount)
	totalStalls := 0
	p2wViol := 0
	baseWins := 0
	baseTurns := 0
	var baseDurMs int64
	for _, r := range results {
		if r.stalled {
			totalStalls++
		}
		if r.visualCombatBonus != 0 {
			p2wViol++
		}
		if r.spec.vowMask == 0 {
			baseline = append(baseline, r)
			if r.victory {
				baseWins++
			}
			baseTurns += r.heroTurns
			baseDurMs += r.durationMs
		} else {
			vowRes = append(vowRes, r)
		}
	}

	out := summaryOutput{
		TotalRuns:        *runs,
		BaselineRuns:     len(baseline),
		VowRuns:          len(vowRes),
		TotalStalls:      totalStalls,
		NonZeroP2WViol:   p2wViol,
		BaselineWinRate:  float64(baseWins) * 100.0 / float64(len(baseline)),
		BaselineAvgTurns: float64(baseTurns) / float64(len(baseline)),
		BaselineAvgSec:   float64(baseDurMs) / float64(len(baseline)) / 1000.0,
		ByRegion:         aggregate(baseline, func(r runResult) string { return r.spec.regionID }),
		ByPartySize:      aggregate(baseline, func(r runResult) string { return fmt.Sprintf("%dp", r.spec.partySize) }),
		ByLeadSpirit:     aggregate(baseline, func(r runResult) string { return r.spec.leadSpiritID }),
		ByFormation:      aggregate(baseline, func(r runResult) string { return r.spec.formationID }),
		ByCurioSchool:    aggregate(baseline, func(r runResult) string { return r.spec.preferredSchool }),
		ByDuration:       aggregate(baseline, func(r runResult) string { return fmt.Sprintf("%dmin", r.spec.durationMinutes) }),
		ByVowMask:        aggregate(results, func(r runResult) string { return fmt.Sprintf("vow_%02d", r.spec.vowMask) }),
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		fmt.Fprintf(os.Stderr, "encode error: %v\n", err)
		os.Exit(1)
	}
}
