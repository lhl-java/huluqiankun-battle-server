package battle

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCoopBattleFullLoopAndZeroP2WVisualSharing(t *testing.T) {
	req := CreateRoomRequest{
		RoomCode:          "888666",
		RegionID:          "huliyun",
		DurationMinutes:   3, // 2 waves: wave 1 mobs, wave 2 boss
		Affixes:           []string{"swift_tide"},
		SharedVisualTheme: "room_spring_fortune",
		SharedVisualOwner: "p1",
		Players: []RoomPlayerSeed{
			{PlayerID: "p1", Nickname: "小满道友", SpiritID: "char_001", SpiritLevel: 5, EquippedSkinID: "skin_caishen_xiaoman"},
			{PlayerID: "p2", Nickname: "砚山道友", SpiritID: "char_003", SpiritLevel: 5},
			{PlayerID: "p3", Nickname: "铃溪道友", SpiritID: "char_004", SpiritLevel: 5},
		},
	}
	room, err := NewRoom("bat_test_1", req, nil)
	if err != nil {
		t.Fatalf("NewRoom failed: %v", err)
	}
	snap := room.Snapshot()
	if snap.SynergyName != "三清同心阵" {
		t.Fatalf("expected 3-role synergy 三清同心阵, got %q", snap.SynergyName)
	}
	if snap.SharedVisualTheme != "room_spring_fortune" || snap.VisualCombatBonus != 0 {
		t.Fatalf("visual sharing invariant failed: theme=%q bonus=%d", snap.SharedVisualTheme, snap.VisualCombatBonus)
	}

	// Quick signal + cooldown test
	room.Step(2000)
	if _, _, err := room.HandleCommand("p1", ClientCommand{Type: "quick_signal", SignalCode: "focus_fire"}); err != nil {
		t.Fatalf("first quick_signal failed: %v", err)
	}
	if _, _, err := room.HandleCommand("p1", ClientCommand{Type: "quick_signal", SignalCode: "hold_steady"}); err == nil {
		t.Fatalf("expected quick_signal cooldown error")
	}

	// Drive battle to wave 1 clear -> curio_vote -> reroll -> vote -> wave 2 victory
	var settlement *SettlementPayload
	rerolled := false
	for step := 0; step < 600 && settlement == nil; step++ {
		snap, settlement = room.Step(200)
		if settlement != nil {
			break
		}
		if snap.Phase == "curio_vote" {
			if !rerolled {
				if _, _, err := room.HandleCommand("p1", ClientCommand{Type: "curio_reroll"}); err != nil {
					t.Fatalf("curio_reroll failed: %v", err)
				}
				rerolled = true
				snap = room.Snapshot()
				if snap.RerollsLeft != MaxCurioRerolls-1 {
					t.Fatalf("expected rerollsLeft=%d, got %d", MaxCurioRerolls-1, snap.RerollsLeft)
				}
			}
			chosen := snap.CurioOptions[0].ID
			for _, pid := range []string{"p1", "p2", "p3"} {
				_, _, _ = room.HandleCommand(pid, ClientCommand{Type: "curio_vote", CurioID: chosen})
			}
			continue
		}
		if snap.Resonance >= MaxResonance {
			_, settlement, _ = room.HandleCommand("p1", ClientCommand{Type: "resonance"})
			continue
		}
		if snap.ActivePlayerID != "" {
			action := "skill1"
			if snap.ActivePlayerID == "p2" && step%2 == 0 {
				action = "guard"
			}
			_, settlement, _ = room.HandleCommand(snap.ActivePlayerID, ClientCommand{Type: "action", Action: action})
		}
	}
	if settlement == nil {
		t.Fatalf("battle did not reach settlement within steps; phase=%s wave=%d", room.Snapshot().Phase, room.Snapshot().Wave)
	}
	if settlement.Result != "victory" {
		t.Fatalf("expected victory, got %q", settlement.Result)
	}
	if settlement.VisualCombatBonus != 0 {
		t.Fatalf("expected VisualCombatBonus == 0, got %d", settlement.VisualCombatBonus)
	}
	if !settlement.BossDefeated || settlement.SpiritShards <= 0 || settlement.PassXP <= 0 {
		t.Fatalf("unexpected settlement metrics: %+v", *settlement)
	}
}

func TestReconnectSessionIDPreventsStaleDisconnectKick(t *testing.T) {
	room, err := NewRoom("bat_reconn", CreateRoomRequest{
		RoomCode: "123456",
		RegionID: "taoxi",
		Players:  []RoomPlayerSeed{{PlayerID: "p1", SpiritID: "char_001"}},
	}, nil)
	if err != nil {
		t.Fatalf("NewRoom: %v", err)
	}
	ch1 := make(chan []byte, 4)
	sid1, ok := room.Connect("p1", ch1)
	if !ok {
		t.Fatal("initial connect failed")
	}
	ch2 := make(chan []byte, 4)
	sid2, ok := room.Connect("p1", ch2)
	if !ok || sid2 <= sid1 {
		t.Fatalf("reconnect failed: sid1=%d sid2=%d", sid1, sid2)
	}
	// Stale connection exits after reconnect succeeded
	room.Disconnect("p1", sid1)
	snap := room.Snapshot()
	if !snap.Actors[0].Connected {
		t.Fatalf("stale disconnect improperly marked reconnected player offline")
	}
	room.Disconnect("p1", sid2)
	if room.Snapshot().Actors[0].Connected {
		t.Fatalf("current disconnect should mark player offline")
	}
}

func TestHTTPAndRealWebSocketPingPongAndCORS(t *testing.T) {
	var settledMu sync.Mutex
	var gotSettlement *SettlementPayload
	platformMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/internal/settlement" {
			var p SettlementPayload
			if err := json.NewDecoder(r.Body).Decode(&p); err == nil {
				settledMu.Lock()
				gotSettlement = &p
				settledMu.Unlock()
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer platformMock.Close()

	srv := NewServer(ServerConfig{
		SharedSecret:        "test-secret",
		PlatformCallbackURL: platformMock.URL,
		TickInterval:        50 * time.Millisecond,
	})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. CORS preflight check
	optReq, _ := http.NewRequest(http.MethodOptions, ts.URL+"/api/catalog", nil)
	optResp, err := http.DefaultClient.Do(optReq)
	if err != nil || optResp.StatusCode != http.StatusNoContent {
		t.Fatalf("CORS preflight failed: err=%v status=%v", err, optResp)
	}
	if optResp.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("missing Access-Control-Allow-Origin header")
	}

	// 2. Create room
	body, _ := json.Marshal(CreateRoomRequest{
		RoomCode:          "654321",
		RegionID:          "qinghuang",
		DurationMinutes:   3,
		SharedVisualTheme: "room_spring_fortune",
		SharedVisualOwner: "p1",
		Players: []RoomPlayerSeed{
			{PlayerID: "p1", Nickname: "道友甲", SpiritID: "char_001"},
			{PlayerID: "p2", Nickname: "道友乙", SpiritID: "char_002"},
		},
	})
	createReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/internal/rooms", bytes.NewReader(body))
	createReq.Header.Set("X-Huli-Secret", "test-secret")
	createResp, err := http.DefaultClient.Do(createReq)
	if err != nil || createResp.StatusCode != http.StatusCreated {
		t.Fatalf("create room failed: err=%v resp=%v", err, createResp)
	}
	var created CreateRoomResponse
	_ = json.NewDecoder(createResp.Body).Decode(&created)
	_ = createResp.Body.Close()
	if created.BattleID == "" || len(created.Tickets) != 2 {
		t.Fatalf("unexpected create response: %+v", created)
	}

	// 3. Reconnect ticket endpoint
	rtBody, _ := json.Marshal(ReconnectTicketRequest{PlayerID: "p1"})
	rtReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/internal/rooms/"+created.BattleID+"/ticket", bytes.NewReader(rtBody))
	rtReq.Header.Set("X-Huli-Secret", "test-secret")
	rtResp, err := http.DefaultClient.Do(rtReq)
	if err != nil || rtResp.StatusCode != http.StatusOK {
		t.Fatalf("reconnect ticket failed: err=%v resp=%v", err, rtResp)
	}
	var rt ReconnectTicketResponse
	_ = json.NewDecoder(rtResp.Body).Decode(&rt)
	_ = rtResp.Body.Close()

	// 4. Real RFC 6455 WS connect + receive snapshot + Ping/Pong
	addr := strings.TrimPrefix(ts.URL, "http://")
	conn, br := dialTestWS(t, addr, "/ws?battleId="+created.BattleID+"&playerId=p1&ticket="+rt.Ticket)
	defer conn.Close()

	firstMsg := readServerTextFrame(t, br)
	var snap BattleSnapshot
	if err := json.Unmarshal(firstMsg, &snap); err != nil {
		t.Fatalf("unmarshal initial snapshot: %v", err)
	}
	if snap.Type != "snapshot" || snap.VisualCombatBonus != 0 || len(snap.Actors) == 0 {
		t.Fatalf("unexpected initial snapshot: %+v", snap)
	}

	writeMaskedClientTextFrame(t, conn, []byte(`{"type":"ping","clientTime":123456789}`))
	gotPong := false
	for i := 0; i < 10; i++ {
		msg := readServerTextFrame(t, br)
		if strings.Contains(string(msg), `"type":"pong"`) && strings.Contains(string(msg), "123456789") {
			gotPong = true
			break
		}
	}
	if !gotPong {
		t.Fatalf("did not receive pong reply over WebSocket")
	}

	// Ensure settlement callback helper works
	srv.deliverSettlement(SettlementPayload{BattleID: created.BattleID, Result: "victory", VisualCombatBonus: 0})
	settledMu.Lock()
	defer settledMu.Unlock()
	if gotSettlement == nil || gotSettlement.BattleID != created.BattleID {
		t.Fatalf("platform settlement callback did not receive payload")
	}
}

func dialTestWS(t *testing.T, addr, path string) (net.Conn, *bufio.Reader) {
	t.Helper()
	c, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		t.Fatalf("dial ws tcp: %v", err)
	}
	keyBytes := make([]byte, 16)
	_, _ = rand.Read(keyBytes)
	req := "GET " + path + " HTTP/1.1\r\n" +
		"Host: " + addr + "\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Key: " + base64.StdEncoding.EncodeToString(keyBytes) + "\r\n" +
		"Sec-WebSocket-Version: 13\r\n\r\n"
	if _, err := c.Write([]byte(req)); err != nil {
		t.Fatalf("write ws handshake: %v", err)
	}
	br := bufio.NewReader(c)
	statusLine, err := br.ReadString('\n')
	if err != nil || !strings.Contains(statusLine, "101") {
		t.Fatalf("ws handshake rejected: %q err=%v", statusLine, err)
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("read ws headers: %v", err)
		}
		if line == "\r\n" {
			break
		}
	}
	return c, br
}

func writeMaskedClientTextFrame(t *testing.T, c net.Conn, payload []byte) {
	t.Helper()
	var buf bytes.Buffer
	buf.WriteByte(0x81)
	n := len(payload)
	if n < 126 {
		buf.WriteByte(byte(0x80 | n))
	} else {
		buf.WriteByte(0x80 | 126)
		var ext [2]byte
		binary.BigEndian.PutUint16(ext[:], uint16(n))
		buf.Write(ext[:])
	}
	mask := [4]byte{0x12, 0x34, 0x56, 0x78}
	buf.Write(mask[:])
	masked := make([]byte, n)
	for i := range payload {
		masked[i] = payload[i] ^ mask[i%4]
	}
	buf.Write(masked)
	if _, err := c.Write(buf.Bytes()); err != nil {
		t.Fatalf("write masked frame: %v", err)
	}
}

func readServerTextFrame(t *testing.T, br *bufio.Reader) []byte {
	t.Helper()
	var hdr [2]byte
	if _, err := io.ReadFull(br, hdr[:]); err != nil {
		t.Fatalf("read frame header: %v", err)
	}
	length := uint64(hdr[1] & 0x7F)
	if length == 126 {
		var ext [2]byte
		_, _ = io.ReadFull(br, ext[:])
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	} else if length == 127 {
		var ext [8]byte
		_, _ = io.ReadFull(br, ext[:])
		length = binary.BigEndian.Uint64(ext[:])
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(br, payload); err != nil {
		t.Fatalf("read frame payload: %v", err)
	}
	return payload
}

func TestExpandedSkill3VulnerabilityPursuitAndBossChargeCounter(t *testing.T) {
	req := CreateRoomRequest{
		RoomCode:        "777111",
		RegionID:        "huliyun",
		DurationMinutes: 3,
		FormationID:     "huyi",
		WeeklyAffixID:   "wuxing_earth",
		Players: []RoomPlayerSeed{
			{PlayerID: "p1", Nickname: "小满", SpiritID: "char_001", OpeningSkillID: "open_gourd_omen", Passive1ID: "pas_break_edge", Passive2ID: "pas_pursuit_vulnerable"},
			{PlayerID: "p2", Nickname: "桃枝", SpiritID: "char_002", OpeningSkillID: "open_spring_blossom", Passive1ID: "pas_breaker_wrath", Passive2ID: "pas_pursuit_break"},
			{PlayerID: "p3", Nickname: "砚山", SpiritID: "char_003", OpeningSkillID: "open_qingxin_barrier", Passive1ID: "pas_iron_counter", Passive2ID: "pas_guard_resonance"},
			{PlayerID: "p4", Nickname: "铃溪", SpiritID: "char_004", OpeningSkillID: "open_mirror_copy", Passive1ID: "pas_healing_shield", Passive2ID: "pas_cleanse_haste"},
		},
	}
	room, err := NewRoom("bat_skill3", req, nil)
	if err != nil {
		t.Fatalf("NewRoom: %v", err)
	}

	// Verify frozen weekly affix & formation
	snap := room.Snapshot()
	if snap.WeeklyAffixID != "wuxing_earth" || snap.FormationID != "huyi" {
		t.Fatalf("expected frozen wuxing_earth + huyi, got %s / %s", snap.WeeklyAffixID, snap.FormationID)
	}

	// 1. Test cross-teammate Vulnerability stacking + automatic pas_pursuit_vulnerable pursuit!
	room.mu.Lock()
	room.TeamOrbEnergy = MaxOrbEnergy
	target := room.Enemies[0]
	target.HP = 5000
	target.MaxHP = 5000
	target.VulnerableStacks = 2
	beforeDmg := room.Heroes[0].DamageDealt
	// Peach (p2) uses skill1 -> pushes target to 3 stacks -> p1 with pas_pursuit_vulnerable auto-pursues!
	room.executeHeroActionLocked(room.Heroes[1], "skill1", target.ActorID)
	afterDmg := room.Heroes[0].DamageDealt
	if target.VulnerableStacks < 3 {
		t.Fatalf("expected >=3 vulnerability stacks, got %d", target.VulnerableStacks)
	}
	if afterDmg <= beforeDmg {
		t.Fatalf("expected p1 pas_pursuit_vulnerable to trigger follow-up damage, before=%d after=%d", beforeDmg, afterDmg)
	}

	// 2. Test char_002 skill3 (花影迷踪步) weaken + ATB boost
	room.TeamOrbEnergy = MaxOrbEnergy
	room.executeHeroActionLocked(room.Heroes[1], "skill3", target.ActorID)
	if target.WeakenTurns != 2 {
		t.Fatalf("expected target WeakenTurns=2 after char_002 skill3, got %d", target.WeakenTurns)
	}

	// 3. Test char_003 skill3 (山岳反震壁) reflect + wuxing_earth team shield on enemy hit
	room.TeamOrbEnergy = MaxOrbEnergy
	tank := room.Heroes[2]
	room.executeHeroActionLocked(tank, "skill3", "")
	if tank.ReflectTurns != 2 || tank.TauntTurns != 2 {
		t.Fatalf("expected ReflectTurns=2 TauntTurns=2, got %d/%d", tank.ReflectTurns, tank.TauntTurns)
	}
	enemyHPBefore := target.HP
	room.applyEnemyHitToHeroLocked(target, tank, 200, false)
	if target.HP >= enemyHPBefore {
		t.Fatalf("expected reflect damage against attacker, hpBefore=%d hpAfter=%d", enemyHPBefore, target.HP)
	}
	if !room.Heroes[0].EarthEmpowered {
		t.Fatalf("expected wuxing_earth to empower teammates when reflect/guard blocks hit")
	}

	// 4. Test char_004 skill3 (生生不息印) saving lethal hit!
	room.TeamOrbEnergy = MaxOrbEnergy
	healer := room.Heroes[3]
	dps := room.Heroes[0]
	dps.Shield = 0
	dps.HP = 50
	room.executeHeroActionLocked(healer, "skill3", dps.ActorID)
	if !dps.ReviveMark {
		t.Fatalf("expected dps to have ReviveMark after char_004 skill3")
	}
	dps.Shield = 0
	room.applyDamageLocked(target, dps, 9999, 1.0, true)
	if !dps.Alive || dps.HP <= 0 || dps.ReviveMark || dps.EverDowned {
		t.Fatalf("ReviveMark failed to rescue hero from lethal blow: alive=%v hp=%d mark=%v downed=%v",
			dps.Alive, dps.HP, dps.ReviveMark, dps.EverDowned)
	}

	// 5. Test Boss Telegraphed Charge + char_001 skill3 (玄镜破甲斩) interrupt!
	boss := &actorRuntime{
		ActorSnapshot: ActorSnapshot{
			ActorID: "boss_test", Side: "enemy", SpeciesID: "boss_001", Name: "墨沼魁", Role: "boss",
			HP: 4000, MaxHP: 4000, Shield: 480, Alive: true, Charging: true, ChargeSkill: "墨海倾天",
		},
		ATK: 160, DEF: 70, SPD: 100,
	}
	room.Enemies = []*actorRuntime{boss}
	room.TeamOrbEnergy = MaxOrbEnergy
	room.Resonance = 20
	resBefore := room.Resonance
	room.executeHeroActionLocked(dps, "skill3", boss.ActorID)
	if boss.Charging || !boss.Stunned {
		t.Fatalf("expected char_001 skill3 to interrupt Boss charge & stun: charging=%v stunned=%v", boss.Charging, boss.Stunned)
	}
	if room.Resonance <= resBefore+30 {
		t.Fatalf("expected skill3 + charge interrupt resonance bonus: before=%d after=%d", resBefore, room.Resonance)
	}
	room.mu.Unlock()
}

func TestWeeklyWuXingDeterminismAndMutuallyExclusivePassives(t *testing.T) {
	cst := time.FixedZone("UTC+8", 8*3600)
	// Just before and just after Monday 05:00 boundary must advance exactly 1 WuXing element
	beforeRollover := time.Date(2026, 1, 12, 4, 59, 59, 0, cst)
	afterRollover := time.Date(2026, 1, 12, 5, 0, 0, 0, cst)
	w0 := CurrentWeeklyWuXing(beforeRollover)
	w1 := CurrentWeeklyWuXing(afterRollover)
	if w0.ID != "wuxing_metal" || w1.ID != "wuxing_wood" {
		t.Fatalf("expected metal -> wood at Monday 05:00 CST boundary, got %s -> %s", w0.ID, w1.ID)
	}
	// 5 weeks later wraps back to metal
	w5 := CurrentWeeklyWuXing(afterRollover.Add(4 * 7 * 24 * time.Hour))
	if w5.ID != "wuxing_metal" {
		t.Fatalf("expected 5-week wrap back to wuxing_metal, got %s", w5.ID)
	}

	// Mutually exclusive passive validation (both in "offense" group must be separated!)
	spec := FindSpirit("char_001")
	_, p1, p2 := NormalizeSpiritLoadout(spec, "open_gourd_omen", "pas_break_edge", "pas_breaker_wrath")
	spec1, _ := FindPassive(p1)
	spec2, _ := FindPassive(p2)
	if spec1.ExclusiveGroup == spec2.ExclusiveGroup {
		t.Fatalf("mutually exclusive passive groups collided: %s (%s) & %s (%s)", p1, spec1.ExclusiveGroup, p2, spec2.ExclusiveGroup)
	}

	// Water week polarity rotation flips every 2 hero turns
	room, err := NewRoom("bat_water", CreateRoomRequest{
		RoomCode:        "555222",
		RegionID:        "huliyun",
		DurationMinutes: 3,
		WeeklyAffixID:   "wuxing_water",
		Players:         []RoomPlayerSeed{{PlayerID: "p1", SpiritID: "char_001"}},
	}, nil)
	if err != nil {
		t.Fatalf("NewRoom water: %v", err)
	}
	if room.Snapshot().PolarityMode != "spirit_surge" {
		t.Fatalf("expected initial water polarity spirit_surge, got %q", room.Snapshot().PolarityMode)
	}
	room.mu.Lock()
	room.Enemies[0].HP = 9000
	room.Enemies[0].MaxHP = 9000
	room.executeHeroActionLocked(room.Heroes[0], "basic", "")
	room.executeHeroActionLocked(room.Heroes[0], "basic", "")
	modeAfter2 := room.PolarityMode
	room.mu.Unlock()
	if modeAfter2 != "blade_edge" {
		t.Fatalf("expected polarity swap to blade_edge after 2 turns, got %q", modeAfter2)
	}
}

func TestSmartAutoAIAndAICompanionsWinBattle(t *testing.T) {
	req := CreateRoomRequest{
		RoomCode:        "999000",
		RegionID:        "huliyun",
		DurationMinutes: 3,
		FormationID:     "tianfu",
		WeeklyAffixID:   "wuxing_fire",
		Players: []RoomPlayerSeed{
			{PlayerID: "human_1", Nickname: "小满真人", SpiritID: "char_001", SpiritLevel: 4, IsAI: false},
			{PlayerID: "ai_2", Nickname: "桃枝仙灵(AI)", SpiritID: "char_002", SpiritLevel: 4, IsAI: true},
			{PlayerID: "ai_3", Nickname: "砚山仙灵(AI)", SpiritID: "char_003", SpiritLevel: 4, IsAI: true},
			{PlayerID: "ai_4", Nickname: "铃溪仙灵(AI)", SpiritID: "char_004", SpiritLevel: 4, IsAI: true},
		},
	}
	room, err := NewRoom("bat_auto_ai", req, nil)
	if err != nil {
		t.Fatalf("NewRoom: %v", err)
	}
	// Enable Smart Auto-Play for human_1
	if _, _, err := room.HandleCommand("human_1", ClientCommand{Type: "toggle_auto"}); err != nil {
		t.Fatalf("toggle_auto failed: %v", err)
	}
	if !room.Snapshot().Actors[0].AutoPlay {
		t.Fatalf("expected human_1 AutoPlay=true")
	}

	var settlement *SettlementPayload
	for step := 0; step < 900 && settlement == nil; step++ {
		snap, s := room.Step(200)
		if s != nil {
			settlement = s
			break
		}
		if snap.Phase == "curio_vote" && len(snap.CurioOptions) > 0 {
			// Only human_1 needs to vote — AI companions never block curio voting!
			_, _, _ = room.HandleCommand("human_1", ClientCommand{Type: "curio_vote", CurioID: snap.CurioOptions[0].ID})
		}
	}
	if settlement == nil || settlement.Result != "victory" {
		t.Fatalf("smart auto AI + AI companions did not win cleanly: settlement=%+v phase=%s", settlement, room.Snapshot().Phase)
	}
	if settlement.MvpPlayerID != "human_1" {
		t.Fatalf("expected human player to receive MVP over AI companions, got %q", settlement.MvpPlayerID)
	}
	if settlement.WeeklyAffixID != "wuxing_fire" || settlement.FormationID != "tianfu" {
		t.Fatalf("unexpected settlement metadata: %+v", *settlement)
	}
}

func TestFivePlayerFlexiblePartyFormationAndNonOverlappingSlots(t *testing.T) {
	req5 := CreateRoomRequest{
		RoomCode:        "555555",
		RegionID:        "huliyun",
		DurationMinutes: 3,
		FormationID:     "tianfu",
		Players: []RoomPlayerSeed{
			{PlayerID: "p1", Nickname: "小满甲", SpiritID: "char_001", SpiritLevel: 4},
			{PlayerID: "p2", Nickname: "桃枝乙", SpiritID: "char_002", SpiritLevel: 4},
			{PlayerID: "p3", Nickname: "砚山丙", SpiritID: "char_003", SpiritLevel: 4},
			{PlayerID: "p4", Nickname: "铃溪丁", SpiritID: "char_004", SpiritLevel: 4},
			{PlayerID: "p5", Nickname: "小满戊", SpiritID: "char_001", SpiritLevel: 4, IsAI: true},
		},
	}
	room, err := NewRoom("bat_5p", req5, nil)
	if err != nil {
		t.Fatalf("5-player NewRoom failed: %v", err)
	}
	snap := room.Snapshot()
	if snap.SynergyName != "五行圆满阵" {
		t.Fatalf("expected 4-role synergy 五行圆满阵 for balanced 5p party, got %q", snap.SynergyName)
	}
	heroCoords := make(map[[2]float64]bool)
	enemyCoords := make(map[[2]float64]bool)
	heroCount, enemyCount := 0, 0
	for _, a := range snap.Actors {
		pt := [2]float64{a.PosX, a.PosY}
		if a.Side == "hero" {
			heroCount++
			if heroCoords[pt] {
				t.Fatalf("overlapping hero slot coordinate %v in 5-player battle", pt)
			}
			heroCoords[pt] = true
		} else {
			enemyCount++
			if enemyCoords[pt] {
				t.Fatalf("overlapping enemy slot coordinate %v in 5-player battle", pt)
			}
			enemyCoords[pt] = true
		}
	}
	if heroCount != 5 || enemyCount != 4 {
		t.Fatalf("expected 5 heroes and 4 wave-1 mobs, got heroes=%d enemies=%d", heroCount, enemyCount)
	}

	// 6th player MUST be rejected
	req6 := req5
	req6.Players = append(req6.Players, RoomPlayerSeed{PlayerID: "p6", SpiritID: "char_002"})
	if _, err := NewRoom("bat_6p", req6, nil); err == nil {
		t.Fatalf("expected error for 6 players exceeding MaxPlayersPerRoom=5")
	}
}

func TestTrialVowsAndVoluntaryAdCurioReroll(t *testing.T) {
	// Invalid vowMask rejected fail-closed
	if _, err := NewRoom("bat_badvow", CreateRoomRequest{
		RoomCode: "111222", RegionID: "huliyun", VowMask: 99,
		Players: []RoomPlayerSeed{{PlayerID: "p1", SpiritID: "char_004"}},
	}, nil); err == nil {
		t.Fatalf("expected invalid vowMask error")
	}

	// Valid Vows: vow_no_heal (1) | vow_no_resonance (2) | vow_iron_boss (4) | vow_tight_pace (8) = 15
	room, err := NewRoom("bat_vow", CreateRoomRequest{
		RoomCode: "333444", RegionID: "huliyun", DurationMinutes: 3, VowMask: 15, ChallengeCardID: "TJC_test",
		Players: []RoomPlayerSeed{
			{PlayerID: "p1", Nickname: "免广道友", SpiritID: "char_004", AdFreeOwned: true},
			{PlayerID: "p2", Nickname: "普通道友", SpiritID: "char_001", AdFreeOwned: false},
		},
	}, nil)
	if err != nil {
		t.Fatalf("NewRoom vow: %v", err)
	}
	snap := room.Snapshot()
	if snap.VowMask != 15 || len(snap.VowNames) != 4 || snap.ChallengeCardID != "TJC_test" {
		t.Fatalf("unexpected vow snapshot: mask=%d names=%v card=%q", snap.VowMask, snap.VowNames, snap.ChallengeCardID)
	}

	// 1. vow_no_resonance blocks team resonance even at 100/100
	room.mu.Lock()
	room.Resonance = MaxResonance
	room.mu.Unlock()
	if _, _, err := room.HandleCommand("p1", ClientCommand{Type: "resonance"}); err == nil {
		t.Fatalf("expected vow_no_resonance to reject resonance")
	}

	// 2. vow_no_heal blocks skill healing (while shields still work!)
	room.mu.Lock()
	room.Heroes[0].HP = 400
	room.TeamOrbEnergy = MaxOrbEnergy
	room.executeHeroActionLocked(room.Heroes[0], "skill1", "")
	hpAfterHeal := room.Heroes[0].HP
	room.mu.Unlock()
	if hpAfterHeal != 400 {
		t.Fatalf("expected vow_no_heal to block skill1 heal, hp=%d", hpAfterHeal)
	}

	// 3. Voluntary ad curio reroll (1x/battle): forced ad rejected, non-ad-free incomplete rejected, ad-free card skips instantly!
	room.mu.Lock()
	room.Phase = "curio_vote"
	room.RerollsLeft = 0
	room.CurioOptions = room.rollCurioOptionsLocked()
	room.mu.Unlock()

	if _, _, err := room.HandleCommand("p2", ClientCommand{Type: "curio_reroll_ad", VoluntaryOptIn: false, AdCompleted: true}); err == nil {
		t.Fatalf("forced ad reroll must be rejected")
	}
	if _, _, err := room.HandleCommand("p2", ClientCommand{Type: "curio_reroll_ad", VoluntaryOptIn: true, AdCompleted: false}); err == nil {
		t.Fatalf("incomplete ad without ad-free card must be rejected")
	}
	if _, _, err := room.HandleCommand("p1", ClientCommand{Type: "curio_reroll_ad", VoluntaryOptIn: true, AdCompleted: false}); err != nil {
		t.Fatalf("ad-free card holder should skip ad reroll immediately: %v", err)
	}
	if _, _, err := room.HandleCommand("p1", ClientCommand{Type: "curio_reroll_ad", VoluntaryOptIn: true, AdCompleted: true}); err == nil {
		t.Fatalf("second ad reroll in same battle must be rejected (max 1/battle)")
	}
}

func TestV4SynergisticCuriosSchoolResonanceTurnRewindAndAIStances(t *testing.T) {
	room, err := NewRoom("bat_v4_synergy", CreateRoomRequest{
		RoomCode:        "444888",
		RegionID:        "huliyun",
		DurationMinutes: 3,
		Players: []RoomPlayerSeed{
			{PlayerID: "p1", Nickname: "小满", SpiritID: "char_001", AdFreeOwned: true, DamageSkinID: "vfx_dmg_gold_jade"},
			{PlayerID: "p2", Nickname: "砚山(AI)", SpiritID: "char_003", IsAI: true, AIStance: "defensive"},
			{PlayerID: "p3", Nickname: "铃溪(AI)", SpiritID: "char_004", IsAI: true, AIStance: "defensive"},
		},
	}, nil)
	if err != nil {
		t.Fatalf("NewRoom v4: %v", err)
	}

	// Verify AIStance & DamageSkinID propagated to snapshot with 0 combat bonus
	snap0 := room.Snapshot()
	if snap0.VisualCombatBonus != 0 || snap0.Actors[0].DamageSkinID != "vfx_dmg_gold_jade" || snap0.Actors[1].AIStance != "defensive" {
		t.Fatalf("expected DamageSkinID and defensive AIStance propagated, got %+v", snap0.Actors)
	}

	room.mu.Lock()
	// 1. Equip >=2 curios of bastion_counter (curio_shield_blade + curio_guard_counter_burst) + sword_break (curio_break_tide + curio_vuln_detonate) + curio_revive_resonance
	for _, cid := range []string{"curio_shield_blade", "curio_guard_counter_burst", "curio_break_tide", "curio_vuln_detonate", "curio_revive_resonance"} {
		c, ok := FindCurio(cid)
		if !ok {
			t.Fatalf("missing V4 curio %s", cid)
		}
		room.ActiveCurios = append(room.ActiveCurios, c)
	}
	schools := room.activeCurioSchoolsLocked()
	if len(schools) < 2 {
		t.Fatalf("expected >=2 active curio schools, got %v", schools)
	}

	// 2. curio_shield_blade: Tank shields DPS -> DPS automatically fires free jade sword follow-up!
	enemy := room.Enemies[0]
	enemy.HP = 4000
	enemy.MaxHP = 4000
	enemy.Shield = 120
	dps := room.Heroes[0]
	tank := room.Heroes[1]
	dpsDmgBefore := dps.DamageDealt
	room.TeamOrbEnergy = MaxOrbEnergy
	room.executeHeroActionLocked(tank, "skill2", "")
	if dps.DamageDealt <= dpsDmgBefore {
		t.Fatalf("curio_shield_blade failed to fire DPS follow-up on teammate shield: before=%d after=%d", dpsDmgBefore, dps.DamageDealt)
	}

	// 3. curio_break_tide: Breaking enemy shield refills +3 orbs & pulls team ATB +250!
	enemy.Shield = 50
	room.TeamOrbEnergy = 3
	dpsATBBefore := dps.ATB
	room.executeHeroActionLocked(dps, "skill3", enemy.ActorID)
	if room.TeamOrbEnergy < 3 || dps.ATB < dpsATBBefore+250 {
		t.Fatalf("curio_break_tide did not trigger on shield break: orbs=%d atbBefore=%d atbAfter=%d", room.TeamOrbEnergy, dpsATBBefore, dps.ATB)
	}

	// 4. curio_vuln_detonate: Hitting 5 Vulnerability stacks auto-detonates & drops to 2 stacks + +18 resonance
	enemy.HP = 3000
	enemy.MaxHP = 3000
	enemy.VulnerableStacks = 4
	resBefore := room.Resonance
	room.addVulnerabilityLocked(enemy, 1)
	if enemy.VulnerableStacks != 2 || enemy.HP >= 3000 || room.Resonance <= resBefore {
		t.Fatalf("curio_vuln_detonate did not trigger at 5 stacks: stacks=%d hp=%d resBefore=%d resAfter=%d",
			enemy.VulnerableStacks, enemy.HP, resBefore, room.Resonance)
	}

	// 5. curio_revive_resonance: Lethal hit triggering ReviveMark fills Resonance to 100 & grants +260 team shield!
	dps.ReviveMark = true
	dps.Shield = 0
	dps.HP = 10
	room.Resonance = 10
	room.applyDamageLocked(enemy, dps, 9999, 1.0, true)
	if !dps.Alive || room.Resonance != MaxResonance || tank.Shield < 260 {
		t.Fatalf("curio_revive_resonance did not fill resonance & team shield: alive=%v res=%d tankShield=%d", dps.Alive, room.Resonance, tank.Shield)
	}

	// 6. Defensive AI stance for healer triggers heal at <82% HP (higher than default 65%)
	dps.HP = int(float64(dps.MaxHP) * 0.75)
	room.TeamOrbEnergy = MaxOrbEnergy
	act, _ := room.chooseSmartAutoActionLocked(room.Heroes[2])
	if act != "skill1" {
		t.Fatalf("expected defensive healer AI to cast skill1 heal at 75%% HP, got %q", act)
	}
	room.mu.Unlock()

	// 7. Turn rewind ("乾坤倒转"): capture before human turn -> execute -> rewind restores HP/orbs & rejects 2nd rewind!
	room.mu.Lock()
	room.RewindUsed = false
	room.TeamOrbEnergy = 6
	enemy.HP = 2500
	room.ActiveActorID = dps.ActorID
	room.mu.Unlock()

	if _, _, err := room.HandleCommand("p1", ClientCommand{Type: "action", Action: "skill1", TargetID: enemy.ActorID}); err != nil {
		t.Fatalf("human action before rewind failed: %v", err)
	}
	snapAfterAct := room.Snapshot()
	if !snapAfterAct.CanRewind || snapAfterAct.TeamOrbEnergy >= 6 {
		t.Fatalf("expected CanRewind=true and orbs spent after human action: canRewind=%v orbs=%d", snapAfterAct.CanRewind, snapAfterAct.TeamOrbEnergy)
	}
	// Forced ad rewind must fail
	if _, _, err := room.HandleCommand("p1", ClientCommand{Type: "rewind_turn", VoluntaryOptIn: false, AdCompleted: true}); err == nil {
		t.Fatalf("forced ad rewind must be rejected")
	}
	// Ad-free holder skips ad instantly and restores enemy HP=2500 & orbs=6!
	snapRewound, _, err := room.HandleCommand("p1", ClientCommand{Type: "rewind_turn", VoluntaryOptIn: true, AdCompleted: false})
	if err != nil {
		t.Fatalf("ad-free rewind_turn failed: %v", err)
	}
	if !snapRewound.RewindUsed || snapRewound.CanRewind || snapRewound.TeamOrbEnergy != 6 {
		t.Fatalf("rewind_turn state mismatch: used=%v canRewind=%v orbs=%d", snapRewound.RewindUsed, snapRewound.CanRewind, snapRewound.TeamOrbEnergy)
	}
	// Second rewind in same battle MUST fail
	if _, _, err := room.HandleCommand("p1", ClientCommand{Type: "rewind_turn", VoluntaryOptIn: true, AdCompleted: true}); err == nil {
		t.Fatalf("second rewind_turn in same battle must be rejected")
	}

	// 8. Challenge Card speedrun rooms MUST reject rewind_turn (preserve fair speedrun leaderboard)
	cardRoom, err := NewRoom("bat_card_norewind", CreateRoomRequest{
		RoomCode: "555999", RegionID: "huliyun", ChallengeCardID: "TJC_pure",
		Players: []RoomPlayerSeed{{PlayerID: "p1", SpiritID: "char_001", AdFreeOwned: true}},
	}, nil)
	if err != nil {
		t.Fatalf("NewRoom card: %v", err)
	}
	if _, _, err := cardRoom.HandleCommand("p1", ClientCommand{Type: "rewind_turn", VoluntaryOptIn: true, AdCompleted: false}); err == nil {
		t.Fatalf("rewind_turn must be blocked on Challenge Card rooms")
	}
}

func TestV6SpectatorDualLockAndTacticalPuzzleMode(t *testing.T) {
	// 1. Spectator dual-lock: AllowSpectateChat=true allows cheers (blocks combat), AllowSpectateChat=false allows watching but blocks cheers!
	allowTrue := true
	roomOpen, err := NewRoom("bat_spec_open", CreateRoomRequest{
		RoomCode:          "610001",
		RegionID:          "huliyun",
		DurationMinutes:   3,
		AllowSpectateChat: &allowTrue,
		Players:           []RoomPlayerSeed{{PlayerID: "p1", Nickname: "主战", SpiritID: "char_001"}},
	}, nil)
	if err != nil {
		t.Fatalf("NewRoom open: %v", err)
	}
	ch := make(chan []byte, 8)
	sid, err := roomOpen.ConnectSpectator("spec_1", "围观道友", ch)
	if err != nil {
		t.Fatalf("ConnectSpectator failed: %v", err)
	}
	if snap := roomOpen.Snapshot(); !snap.AllowSpectateChat || snap.SpectatorCount != 1 {
		t.Fatalf("expected allowSpectateChat=true spectatorCount=1, got %+v", snap)
	}
	// Combat command from spectator MUST be rejected
	if _, err := roomOpen.HandleSpectatorCommand(sid, ClientCommand{Type: "action", Action: "basic"}); err == nil {
		t.Fatalf("expected spectator combat action to be rejected")
	}
	// Preset cheer succeeds and enters RecentSignals
	snapCheer, err := roomOpen.HandleSpectatorCommand(sid, ClientCommand{Type: "spectate_cheer", SignalCode: "cheer_break"})
	if err != nil {
		t.Fatalf("spectate_cheer failed: %v", err)
	}
	if len(snapCheer.RecentSignals) == 0 || snapCheer.RecentSignals[len(snapCheer.RecentSignals)-1].SignalCode != "cheer_break" {
		t.Fatalf("expected cheer_break in RecentSignals, got %+v", snapCheer.RecentSignals)
	}
	// Immediate second cheer blocked by cooldown
	if _, err := roomOpen.HandleSpectatorCommand(sid, ClientCommand{Type: "spectate_cheer", SignalCode: "cheer_nice"}); err == nil {
		t.Fatalf("expected spectate cheer cooldown error")
	}
	roomOpen.DisconnectSpectator(sid)
	if roomOpen.Snapshot().SpectatorCount != 0 {
		t.Fatalf("expected spectatorCount=0 after disconnect")
	}

	// Dual-lock silent spectate: watching works, cheers blocked!
	allowFalse := false
	roomSilent, err := NewRoom("bat_spec_silent", CreateRoomRequest{
		RoomCode:          "610002",
		RegionID:          "huliyun",
		DurationMinutes:   3,
		AllowSpectateChat: &allowFalse,
		Players:           []RoomPlayerSeed{{PlayerID: "p1", Nickname: "清静道友", SpiritID: "char_001"}},
	}, nil)
	if err != nil {
		t.Fatalf("NewRoom silent: %v", err)
	}
	sid2, err := roomSilent.ConnectSpectator("spec_2", "路人", make(chan []byte, 8))
	if err != nil || roomSilent.Snapshot().SpectatorCount != 1 || roomSilent.Snapshot().AllowSpectateChat {
		t.Fatalf("silent spectate setup invalid: err=%v snap=%+v", err, roomSilent.Snapshot())
	}
	if _, err := roomSilent.HandleSpectatorCommand(sid2, ClientCommand{Type: "spectate_cheer", SignalCode: "cheer_nice"}); err == nil {
		t.Fatalf("expected cheer rejected when allowSpectateChat=false")
	}

	// 2. Tactical Puzzle Mode: banned action rejected, fail-closed turn-limit defeat, zero economic rewards, and clean victory!
	puzFail, err := NewRoom("bat_puz_fail", CreateRoomRequest{
		RoomCode: "PUZ001",
		RegionID: "huliyun",
		Puzzle: &PuzzleConfig{
			PuzzleID:       "PUZ_test_fail",
			Title:          "禁招一回合测",
			SpecRevision:   2,
			IsAuthorVerify: true,
			MaxHeroTurns:   1,
			HeroHPPercent:  80,
			StartingOrbs:   6,
			EnemyKind:      "boss",
			EnemyCount:     1,
			EnemyHPPercent: 100,
			EnemyShield:    400,
			EnemyCharging:  true,
			BannedAction:   "skill3",
		},
		Players: []RoomPlayerSeed{{PlayerID: "p1", Nickname: "出题人", SpiritID: "char_001", SpiritLevel: 20}},
	}, nil)
	if err != nil {
		t.Fatalf("NewRoom puzzle fail: %v", err)
	}
	pSnap := puzFail.Snapshot()
	if pSnap.PuzzleID != "PUZ_test_fail" || pSnap.PuzzleMaxTurns != 1 || pSnap.PuzzleBannedAction != "skill3" || pSnap.CanRewind {
		t.Fatalf("unexpected puzzle snapshot: %+v", pSnap)
	}
	// Step until hero's turn
	for i := 0; i < 40 && puzFail.Snapshot().ActiveActorID == ""; i++ {
		puzFail.Step(100)
	}
	// Banned action rejected
	if _, _, err := puzFail.HandleCommand("p1", ClientCommand{Type: "action", Action: "skill3"}); err == nil {
		t.Fatalf("expected banned puzzle action skill3 to be rejected")
	}
	// Using basic fails to kill full-HP boss in 1 turn -> fail-closed defeat with 0 shards/coins/xp!
	_, settleFail, err := puzFail.HandleCommand("p1", ClientCommand{Type: "action", Action: "basic"})
	if err != nil {
		t.Fatalf("puzzle basic action failed: %v", err)
	}
	if settleFail == nil || settleFail.Result != "defeat" || settleFail.SpiritShards != 0 || settleFail.CosmeticCoins != 0 || settleFail.PassXP != 0 {
		t.Fatalf("expected fail-closed defeat with zero rewards, got %+v", settleFail)
	}

	// Solvable puzzle clears cleanly with PuzzleID/Rev/Verify metadata and 0 economic rewards!
	puzWin, err := NewRoom("bat_puz_win", CreateRoomRequest{
		RoomCode: "PUZ002",
		RegionID: "huliyun",
		Puzzle: &PuzzleConfig{
			PuzzleID:       "PUZ_test_win",
			Title:          "残血破阵一击",
			SpecRevision:   1,
			IsAuthorVerify: true,
			MaxHeroTurns:   2,
			HeroHPPercent:  100,
			StartingOrbs:   8,
			EnemyKind:      "mob",
			EnemyCount:     1,
			EnemyHPPercent: 10,
			EnemyShield:    0,
		},
		Players: []RoomPlayerSeed{{PlayerID: "p1", Nickname: "出题人", SpiritID: "char_001", SpiritLevel: 1}},
	}, nil)
	if err != nil {
		t.Fatalf("NewRoom puzzle win: %v", err)
	}
	for i := 0; i < 40 && puzWin.Snapshot().ActiveActorID == ""; i++ {
		puzWin.Step(100)
	}
	_, settleWin, err := puzWin.HandleCommand("p1", ClientCommand{Type: "action", Action: "skill1"})
	if err != nil {
		t.Fatalf("puzzle win action failed: %v", err)
	}
	if settleWin == nil || settleWin.Result != "victory" || settleWin.PuzzleID != "PUZ_test_win" || !settleWin.PuzzleIsVerify || settleWin.SpiritShards != 0 || settleWin.CosmeticCoins != 0 || settleWin.PassXP != 0 {
		t.Fatalf("unexpected puzzle win settlement: %+v", settleWin)
	}
}

func TestPuzzleRewindBlockedAndCurioOptionsAvoidDuplicates(t *testing.T) {
	puzRoom, err := NewRoom("bat_puz_norewind", CreateRoomRequest{
		RoomCode: "PUZNRW",
		RegionID: "huliyun",
		Puzzle: &PuzzleConfig{
			PuzzleID:       "PUZ_norewind",
			Title:          "残局禁悔棋测试",
			SpecRevision:   1,
			IsAuthorVerify: true,
			MaxHeroTurns:   2,
			HeroHPPercent:  100,
			StartingOrbs:   8,
			EnemyKind:      "mob",
			EnemyCount:     1,
			EnemyHPPercent: 80,
		},
		Players: []RoomPlayerSeed{{PlayerID: "p1", Nickname: "棋手", SpiritID: "char_001", SpiritLevel: 1}},
	}, nil)
	if err != nil {
		t.Fatalf("NewRoom puzzle: %v", err)
	}
	for i := 0; i < 40 && puzRoom.Snapshot().ActiveActorID == ""; i++ {
		puzRoom.Step(100)
	}
	if _, _, err := puzRoom.HandleCommand("p1", ClientCommand{Type: "action", Action: "basic"}); err != nil {
		t.Fatalf("puzzle basic action failed: %v", err)
	}
	if snap := puzRoom.Snapshot(); snap.CanRewind {
		t.Fatalf("expected CanRewind=false in puzzle mode")
	}
	if _, _, err := puzRoom.HandleCommand("p1", ClientCommand{
		Type:           "rewind_turn",
		VoluntaryOptIn: true,
		AdCompleted:    true,
	}); err == nil {
		t.Fatalf("expected direct rewind_turn command to be rejected in Tactical Puzzle rooms")
	}

	// Verify rollCurioOptionsLocked excludes already-owned ActiveCurios whenever >= 3 unowned curios remain
	curioRoom, err := NewRoom("bat_curio_nodup", CreateRoomRequest{
		RoomCode:        "CURIO1",
		RegionID:        "huliyun",
		DurationMinutes: 6,
		Players:         []RoomPlayerSeed{{PlayerID: "p1", Nickname: "道友", SpiritID: "char_001", SpiritLevel: 5}},
	}, nil)
	if err != nil {
		t.Fatalf("NewRoom curio: %v", err)
	}
	curioRoom.mu.Lock()
	ownedCount := len(CurioCatalog) - 3
	ownedSet := make(map[string]bool, ownedCount)
	for i := 0; i < ownedCount; i++ {
		curioRoom.ActiveCurios = append(curioRoom.ActiveCurios, CurioCatalog[i])
		ownedSet[CurioCatalog[i].ID] = true
	}
	for trial := 0; trial < 10; trial++ {
		opts := curioRoom.rollCurioOptionsLocked()
		if len(opts) != 3 {
			curioRoom.mu.Unlock()
			t.Fatalf("expected 3 curio options, got %d", len(opts))
		}
		seenOpt := make(map[string]bool, 3)
		for _, opt := range opts {
			if ownedSet[opt.ID] {
				curioRoom.mu.Unlock()
				t.Fatalf("rollCurioOptionsLocked offered already-owned curio %s", opt.ID)
			}
			if seenOpt[opt.ID] {
				curioRoom.mu.Unlock()
				t.Fatalf("rollCurioOptionsLocked offered duplicate option %s", opt.ID)
			}
			seenOpt[opt.ID] = true
		}
	}
	curioRoom.mu.Unlock()
}

func TestBroadcastDisconnectNoPanicAndRoomEviction(t *testing.T) {
	oldRetention := finishedRoomRetention
	finishedRoomRetention = 25 * time.Millisecond
	t.Cleanup(func() { finishedRoomRetention = oldRetention })

	srv := NewServer(ServerConfig{
		SharedSecret: "test-secret",
		TickInterval: 20 * time.Millisecond,
	})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	body, _ := json.Marshal(CreateRoomRequest{
		RoomCode:        "SOAK01",
		RegionID:        "huliyun",
		DurationMinutes: 3,
		Players:         []RoomPlayerSeed{{PlayerID: "p1", Nickname: "并发测", SpiritID: "char_001"}},
	})
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/internal/rooms", bytes.NewReader(body))
	req.Header.Set("X-Huli-Secret", "test-secret")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("create room failed: err=%v resp=%v", err, resp)
	}
	var created CreateRoomResponse
	_ = json.NewDecoder(resp.Body).Decode(&created)
	_ = resp.Body.Close()

	wsAddr := strings.TrimPrefix(ts.URL, "http://")
	wsPath := "/ws?battleId=" + created.BattleID + "&playerId=p1&ticket=" + created.Tickets[0].Ticket

	// Hammer Broadcast while repeatedly connecting/disconnecting WebSocket clients under -race.
	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		srv.mu.RLock()
		rm := srv.rooms[created.BattleID]
		srv.mu.RUnlock()
		payload := []byte(`{"type":"snapshot","phase":"active"}`)
		for {
			select {
			case <-stop:
				return
			default:
				if rm != nil {
					rm.Broadcast(payload)
				}
			}
		}
	}()

	for i := 0; i < 6; i++ {
		c, _ := dialTestWS(t, wsAddr, wsPath)
		time.Sleep(5 * time.Millisecond)
		_ = c.Close()
	}
	close(stop)
	wg.Wait()

	// Finish room and verify eviction removes it from s.rooms after retention window.
	srv.mu.RLock()
	rm := srv.rooms[created.BattleID]
	srv.mu.RUnlock()
	rm.mu.Lock()
	rm.finishLocked("victory")
	rm.mu.Unlock()

	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		srv.mu.RLock()
		_, exists := srv.rooms[created.BattleID]
		srv.mu.RUnlock()
		if !exists {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("expected finished room %s to be evicted from s.rooms", created.BattleID)
}

func TestWebSocketInboundRateLimitRejectsFlood(t *testing.T) {
	srv := NewServer(ServerConfig{
		SharedSecret: "rl-secret",
		TickInterval: 200 * time.Millisecond,
	})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	body, _ := json.Marshal(CreateRoomRequest{
		RoomCode:        "RATELM",
		RegionID:        "huliyun",
		DurationMinutes: 3,
		Players:         []RoomPlayerSeed{{PlayerID: "p1", Nickname: "限流测", SpiritID: "char_001"}},
	})
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/internal/rooms", bytes.NewReader(body))
	req.Header.Set("X-Huli-Secret", "rl-secret")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("create room failed: err=%v resp=%v", err, resp)
	}
	var created CreateRoomResponse
	_ = json.NewDecoder(resp.Body).Decode(&created)
	_ = resp.Body.Close()

	wsAddr := strings.TrimPrefix(ts.URL, "http://")
	c, br := dialTestWS(t, wsAddr, "/ws?battleId="+created.BattleID+"&playerId=p1&ticket="+created.Tickets[0].Ticket)
	defer c.Close()

	// Send 50 rapid ping commands to exceed the 40-message burst cap
	pingPayload := []byte(`{"type":"ping","clientTime":123}`)
	for i := 0; i < 50; i++ {
		writeMaskedClientTextFrame(t, c, pingPayload)
	}
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	sawRateLimit := false
	for i := 0; i < 80; i++ {
		msg := readServerTextFrame(t, br)
		if strings.Contains(string(msg), "rate limit exceeded") {
			sawRateLimit = true
			break
		}
	}
	if !sawRateLimit {
		t.Fatal("expected WebSocket flood to trigger rate limit exceeded error")
	}
}

func TestWoodWeekSoloSupportNoResonanceNeverStalemates(t *testing.T) {
	room, err := NewRoom("bat_wood_nostall", CreateRoomRequest{
		RoomCode:        "WOOD01",
		RegionID:        "yunfeng",
		DurationMinutes: 3,
		FormationID:     "yunchui",
		WeeklyAffixID:   "wuxing_wood",
		VowMask:         2, // vow_no_resonance
		Players: []RoomPlayerSeed{
			{PlayerID: "solo_healer", Nickname: "铃溪独行", SpiritID: "char_004", SpiritLevel: 15},
		},
	}, nil)
	if err != nil {
		t.Fatalf("NewRoom wood solo: %v", err)
	}
	_, _, _ = room.HandleCommand("solo_healer", ClientCommand{Type: "toggle_auto"})

	var settlement *SettlementPayload
	for step := 0; step < 1600 && settlement == nil; step++ {
		snap, s := room.Step(200)
		if s != nil {
			settlement = s
			break
		}
		if snap.Phase == "curio_vote" && len(snap.CurioOptions) > 0 {
			_, _, _ = room.HandleCommand("solo_healer", ClientCommand{Type: "curio_vote", CurioID: snap.CurioOptions[0].ID})
		}
	}
	if settlement == nil {
		t.Fatal("expected solo healer in wuxing_wood + vow_no_resonance to finish decisively without stalemating")
	}
}
