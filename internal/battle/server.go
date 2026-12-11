package battle

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lhl-java/huluqiankun-battle-server/internal/ws"
)

var finishedRoomRetention = 2 * time.Minute

type ServerConfig struct {
	SharedSecret        string
	PlatformCallbackURL string
	TickInterval        time.Duration
	LLMDirector         LLMDirectorConfig
}

type Server struct {
	cfg      ServerConfig
	mu       sync.RWMutex
	rooms    map[string]*Room
	seq      atomic.Uint64
	httpCli  *http.Client
	director StrategicDirector
}

func NewServer(cfg ServerConfig) *Server {
	if cfg.SharedSecret == "" {
		cfg.SharedSecret = "huli-dev-shared-secret"
	}
	if cfg.TickInterval <= 0 {
		cfg.TickInterval = 100 * time.Millisecond
	}
	var director StrategicDirector
	if d := NewOpenAICompatDirector(cfg.LLMDirector); d != nil {
		director = d
	}
	return &Server{
		cfg:      cfg,
		rooms:    make(map[string]*Room),
		httpCli:  &http.Client{Timeout: 5 * time.Second},
		director: director,
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", s.handleHealth)
	mux.HandleFunc("/api/catalog", s.handleCatalog)
	mux.HandleFunc("/internal/rooms", s.handleCreateRoom)
	mux.HandleFunc("/internal/rooms/", s.handleRoomTicket)
	mux.HandleFunc("/api/battles/", s.handleGetBattle)
	mux.HandleFunc("/ws", s.handleWS)
	return corsMiddleware(mux)
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Platform, X-Huli-Secret")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) SignTicket(battleID, playerID string, expUnix int64) string {
	mac := hmac.New(sha256.New, []byte(s.cfg.SharedSecret))
	fmt.Fprintf(mac, "%s|%s|%d", battleID, playerID, expUnix)
	sig := hex.EncodeToString(mac.Sum(nil))
	return fmt.Sprintf("%d.%s", expUnix, sig)
}

func (s *Server) VerifyTicket(battleID, playerID, ticket string) bool {
	parts := strings.Split(ticket, ".")
	if len(parts) != 2 {
		return false
	}
	exp, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return false
	}
	expected := s.SignTicket(battleID, playerID, exp)
	return hmac.Equal([]byte(expected), []byte(ticket))
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	activeRooms := len(s.rooms)
	s.mu.RUnlock()
	aiMode := "utility_local"
	aiStats := DirectorStats{Mode: "utility_local", Scope: "local"}
	if s.director != nil {
		aiMode = s.director.Mode()
		aiStats = s.director.Stats()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":          "ok",
		"service":         "huluqiankun-battle-server",
		"activeRooms":     activeRooms,
		"zeroP2W":         true,
		"aiDirectorMode":  aiMode,
		"aiDirectorStats": aiStats,
	})
}

type CatalogResponse struct {
	Spirits       []SpiritSpec       `json:"spirits"`
	Openings      []OpeningSkillSpec `json:"openings"`
	Passives      []PassiveSpec      `json:"passives"`
	Formations    []FormationSpec    `json:"formations"`
	Vows          []VowSpec          `json:"vows"`
	WeeklyAffixes []WeeklyWuXingSpec `json:"weeklyAffixes"`
	CurrentWeekly WeeklyWuXingSpec   `json:"currentWeekly"`
	Regions       []RegionSpec       `json:"regions"`
	Affixes       []AffixSpec        `json:"affixes"`
	Curios        []CurioSpec        `json:"curios"`
	CurioSchools  []CurioSchoolSpec  `json:"curioSchools"`
}

func (s *Server) handleCatalog(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, CatalogResponse{
		Spirits:       SpiritCatalog,
		Openings:      OpeningSkillCatalog,
		Passives:      PassiveCatalog,
		Formations:    FormationCatalog,
		Vows:          VowCatalog,
		WeeklyAffixes: WeeklyWuXingCatalog,
		CurrentWeekly: CurrentWeeklyWuXing(time.Now()),
		Regions:       RegionCatalog,
		Affixes:       AffixCatalog,
		Curios:        CurioCatalog,
		CurioSchools:  CurioSchoolCatalog,
	})
}

type TicketGrant struct {
	PlayerID string `json:"playerId"`
	Ticket   string `json:"ticket"`
}

type CreateRoomResponse struct {
	BattleID string        `json:"battleId"`
	WsPath   string        `json:"wsPath"`
	Tickets  []TicketGrant `json:"tickets"`
}

func (s *Server) handleCreateRoom(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	if !s.checkInternalSecret(r) {
		writeErr(w, http.StatusUnauthorized, "invalid internal secret")
		return
	}
	var req CreateRoomRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	battleID := fmt.Sprintf("bat_%d_%d", time.Now().Unix(), s.seq.Add(1))
	room, err := NewRoom(battleID, req, s.deliverSettlement)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.director != nil {
		room.SetStrategicDirector(s.director)
		room.mu.Lock()
		room.maybeTriggerAsyncDirectorLocked("wave_start")
		room.mu.Unlock()
	}
	s.mu.Lock()
	s.rooms[battleID] = room
	s.mu.Unlock()

	go s.runRoomLoop(room)

	exp := time.Now().Add(30 * time.Minute).Unix()
	tickets := make([]TicketGrant, 0, len(req.Players))
	for _, p := range req.Players {
		tickets = append(tickets, TicketGrant{
			PlayerID: p.PlayerID,
			Ticket:   s.SignTicket(battleID, p.PlayerID, exp),
		})
	}
	writeJSON(w, http.StatusCreated, CreateRoomResponse{
		BattleID: battleID,
		WsPath:   "/ws",
		Tickets:  tickets,
	})
}

type ReconnectTicketRequest struct {
	PlayerID string `json:"playerId"`
	Role     string `json:"role,omitempty"` // "" (hero) or "spectator"
}

type ReconnectTicketResponse struct {
	BattleID string `json:"battleId"`
	PlayerID string `json:"playerId"`
	Ticket   string `json:"ticket"`
	WsPath   string `json:"wsPath"`
}

func (s *Server) handleRoomTicket(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	if !s.checkInternalSecret(r) {
		writeErr(w, http.StatusUnauthorized, "invalid internal secret")
		return
	}
	trimmed := strings.TrimPrefix(r.URL.Path, "/internal/rooms/")
	if !strings.HasSuffix(trimmed, "/ticket") {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	battleID := strings.TrimSuffix(trimmed, "/ticket")
	var req ReconnectTicketRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	room := s.getRoom(battleID)
	if room == nil {
		writeErr(w, http.StatusNotFound, "battle not found")
		return
	}
	exp := time.Now().Add(30 * time.Minute).Unix()
	if req.Role == "spectator" {
		if req.PlayerID == "" {
			writeErr(w, http.StatusBadRequest, "playerId required")
			return
		}
		writeJSON(w, http.StatusOK, ReconnectTicketResponse{
			BattleID: battleID,
			PlayerID: req.PlayerID,
			Ticket:   s.SignTicket(battleID, "spec:"+req.PlayerID, exp),
			WsPath:   "/ws",
		})
		return
	}
	if !room.HasPlayer(req.PlayerID) {
		writeErr(w, http.StatusForbidden, "player not in battle")
		return
	}
	writeJSON(w, http.StatusOK, ReconnectTicketResponse{
		BattleID: battleID,
		PlayerID: req.PlayerID,
		Ticket:   s.SignTicket(battleID, req.PlayerID, exp),
		WsPath:   "/ws",
	})
}

func (s *Server) handleGetBattle(w http.ResponseWriter, r *http.Request) {
	battleID := strings.TrimPrefix(r.URL.Path, "/api/battles/")
	room := s.getRoom(battleID)
	if room == nil {
		writeErr(w, http.StatusNotFound, "battle not found")
		return
	}
	writeJSON(w, http.StatusOK, room.Snapshot())
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	battleID := q.Get("battleId")
	playerID := q.Get("playerId")
	ticket := q.Get("ticket")
	role := q.Get("role")
	isSpectator := role == "spectator"
	verifySubject := playerID
	if isSpectator {
		verifySubject = "spec:" + playerID
	}
	if battleID == "" || playerID == "" || !s.VerifyTicket(battleID, verifySubject, ticket) {
		writeErr(w, http.StatusUnauthorized, "invalid battle ticket")
		return
	}
	room := s.getRoom(battleID)
	if room == nil {
		writeErr(w, http.StatusNotFound, "battle not found")
		return
	}
	conn, err := ws.Upgrade(w, r)
	if err != nil {
		log.Printf("ws upgrade failed: %v", err)
		return
	}
	outCh := make(chan []byte, 32)
	var sessionID uint64
	if isSpectator {
		sid, err := room.ConnectSpectator(playerID, q.Get("nickname"), outCh)
		if err != nil {
			_ = conn.Close()
			return
		}
		sessionID = sid
	} else {
		sid, ok := room.Connect(playerID, outCh)
		if !ok {
			_ = conn.Close()
			return
		}
		sessionID = sid
	}

	// Immediately send initial authoritative snapshot
	if raw, err := json.Marshal(room.Snapshot()); err == nil {
		_ = conn.WriteText(raw)
	}

	stopCh := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stopCh:
				return
			case msg := <-outCh:
				if err := conn.WriteText(msg); err != nil {
					return
				}
			}
		}
	}()

	defer func() {
		if isSpectator {
			room.DisconnectSpectator(sessionID)
		} else {
			room.Disconnect(playerID, sessionID)
		}
		close(stopCh)
		_ = conn.Close()
		<-done
	}()

	const (
		wsRateBurst   = 40.0
		wsRatePerSec  = 25.0
	)
	rateTokens := wsRateBurst
	lastRateAt := time.Now()

	for {
		raw, err := conn.ReadText(60 * time.Second)
		if err != nil {
			return
		}
		now := time.Now()
		rateTokens += now.Sub(lastRateAt).Seconds() * wsRatePerSec
		if rateTokens > wsRateBurst {
			rateTokens = wsRateBurst
		}
		lastRateAt = now
		if rateTokens < 1.0 {
			errMsg, _ := json.Marshal(map[string]any{
				"type":    "error",
				"message": "rate limit exceeded",
			})
			_ = conn.WriteText(errMsg)
			continue
		}
		rateTokens -= 1.0

		var cmd ClientCommand
		if err := json.Unmarshal(raw, &cmd); err != nil {
			continue
		}
		if cmd.Type == "ping" {
			pong, _ := json.Marshal(map[string]any{
				"type":       "pong",
				"clientTime": cmd.ClientTime,
				"serverTime": time.Now().UnixMilli(),
			})
			_ = conn.WriteText(pong)
			continue
		}
		if isSpectator {
			snap, cmdErr := room.HandleSpectatorCommand(sessionID, cmd)
			if cmdErr != nil {
				errMsg, _ := json.Marshal(map[string]any{
					"type":    "error",
					"message": cmdErr.Error(),
				})
				_ = conn.WriteText(errMsg)
				continue
			}
			if b, err := json.Marshal(snap); err == nil {
				room.Broadcast(b)
			}
			continue
		}
		snap, settlement, cmdErr := room.HandleCommand(playerID, cmd)
		if cmdErr != nil {
			errMsg, _ := json.Marshal(map[string]any{
				"type":    "error",
				"message": cmdErr.Error(),
			})
			_ = conn.WriteText(errMsg)
			continue
		}
		if b, err := json.Marshal(snap); err == nil {
			room.Broadcast(b)
		}
		if settlement != nil {
			go s.deliverSettlement(*settlement)
		}
	}
}

func (s *Server) runRoomLoop(room *Room) {
	ticker := time.NewTicker(s.cfg.TickInterval)
	defer ticker.Stop()
	dtMs := s.cfg.TickInterval.Milliseconds()
	if dtMs <= 0 {
		dtMs = 100
	}
	for range ticker.C {
		snap, settlement := room.Step(dtMs)
		if b, err := json.Marshal(snap); err == nil {
			room.Broadcast(b)
		}
		if settlement != nil {
			go s.deliverSettlement(*settlement)
		}
		if snap.Phase == "finished" {
			s.scheduleRoomCleanup(room.BattleID, room)
			return
		}
	}
}

func (s *Server) scheduleRoomCleanup(battleID string, target *Room) {
	retention := finishedRoomRetention
	if retention <= 0 {
		s.mu.Lock()
		if s.rooms[battleID] == target {
			delete(s.rooms, battleID)
		}
		s.mu.Unlock()
		return
	}
	time.AfterFunc(retention, func() {
		s.mu.Lock()
		if s.rooms[battleID] == target {
			delete(s.rooms, battleID)
		}
		s.mu.Unlock()
	})
}

func (s *Server) deliverSettlement(payload SettlementPayload) {
	if s.cfg.PlatformCallbackURL == "" {
		return
	}
	url := strings.TrimRight(s.cfg.PlatformCallbackURL, "/") + "/internal/settlement"
	body, err := json.Marshal(payload)
	if err != nil {
		return
	}
	for attempt := 0; attempt < 3; attempt++ {
		req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			return
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Huli-Secret", s.cfg.SharedSecret)
		resp, err := s.httpCli.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				return
			}
		}
		time.Sleep(time.Duration(attempt+1) * 300 * time.Millisecond)
	}
	log.Printf("settlement callback failed for battle %s -> %s", payload.BattleID, url)
}

func (s *Server) getRoom(battleID string) *Room {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.rooms[battleID]
}

func (s *Server) checkInternalSecret(r *http.Request) bool {
	got := r.Header.Get("X-Huli-Secret")
	return hmac.Equal([]byte(got), []byte(s.cfg.SharedSecret))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
