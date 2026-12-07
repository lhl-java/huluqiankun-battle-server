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
