package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/luyuan-cpp/linghudazhuozhan-server-battle/internal/ai"
	"github.com/luyuan-cpp/linghudazhuozhan-server-battle/internal/protocol"
	"github.com/luyuan-cpp/linghudazhuozhan-server-battle/internal/quota"
	"github.com/luyuan-cpp/linghudazhuozhan-server-battle/internal/sim"
	"github.com/luyuan-cpp/linghudazhuozhan-server-battle/internal/ws"
)

type clientSession struct {
	conn   *ws.Conn
	sendCh chan []byte
	done   chan struct{}
	once   sync.Once
}

func newClientSession(conn *ws.Conn) *clientSession {
	cs := &clientSession{
		conn:   conn,
		sendCh: make(chan []byte, 4),
		done:   make(chan struct{}),
	}
	go cs.writePump()
	return cs
}

func (cs *clientSession) writePump() {
	defer func() { _ = cs.conn.Close() }()
	for {
		select {
		case <-cs.done:
			return
		case msg, ok := <-cs.sendCh:
			if !ok {
				return
			}
			if err := cs.conn.WriteText(msg); err != nil {
				return
			}
		}
	}
}

// enqueueLatest pushes a frame without blocking the 20Hz simulation loop; slow consumers drop stale snapshots.
func (cs *clientSession) enqueueLatest(data []byte, critical bool) {
	if critical {
		select {
		case cs.sendCh <- data:
			return
		default:
			select {
			case <-cs.sendCh:
			default:
			}
			select {
			case cs.sendCh <- data:
			default:
			}
		}
		return
	}
	select {
	case cs.sendCh <- data:
	default:
		select {
		case <-cs.sendCh:
		default:
		}
		select {
		case cs.sendCh <- data:
		default:
		}
	}
}

func (cs *clientSession) close() {
	cs.once.Do(func() { close(cs.done) })
	_ = cs.conn.Close()
}

type roomSession struct {
	engine      *sim.RoomEngine
	mu          sync.Mutex
	conns       map[string]*clientSession
	stopCh      chan struct{}
	stopOnce    sync.Once
	lastActive  time.Time
	finishedAt  time.Time
	settledOnce sync.Once
	llmInFlight atomic.Bool
	lastLLMCall time.Time
}

func (rs *roomSession) closeStop() {
	rs.stopOnce.Do(func() { close(rs.stopCh) })
}

// BattleServer hosts internal room creation + WebSocket real-time battles + signed settlement callback.
type BattleServer struct {
	limits     quota.Table
	secret     string
	httpClient *http.Client
	director   *ai.Director

	mu    sync.RWMutex
	rooms map[string]*roomSession
}

func NewBattleServer(secret string) *BattleServer {
	s := &BattleServer{
		secret: secret,
		httpClient: &http.Client{
			Timeout: 5 * time.Second,
		},
		director: ai.NewDirector(ai.LoadConfigFromEnv()),
		rooms:    make(map[string]*roomSession),
	}
	go s.gcLoop()
	return s
}

func (s *BattleServer) SetDirector(d *ai.Director) {
	s.mu.Lock()
	s.director = d
	s.mu.Unlock()
}

func (s *BattleServer) DirectorEnabled() (bool, string) {
	s.mu.RLock()
	d := s.director
	s.mu.RUnlock()
	if d == nil || !d.Enabled() {
		return false, ""
	}
	return true, d.Model()
}

func (s *BattleServer) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.handleHealth)
	mux.HandleFunc("/internal/rooms/create", s.handleCreateRoom)
	mux.HandleFunc("/ws", s.handleWS)
	return withCORS(mux)
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-LH-Signature")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *BattleServer) handleHealth(w http.ResponseWriter, _ *http.Request) {
	s.mu.RLock()
	activeRooms := len(s.rooms)
	d := s.director
	s.mu.RUnlock()
	llmEnabled := d != nil && d.Enabled()
	llmModel := ""
	if llmEnabled {
		llmModel = d.Model()
	}
	writeJSON(w, http.StatusOK, struct {
		OK                 bool   `json:"ok"`
		Service            string `json:"service"`
		ActiveRooms        int    `json:"active_rooms"`
		LLMDirectorEnabled bool   `json:"llm_director_enabled"`
		LLMModel           string `json:"llm_model,omitempty"`
	}{OK: true, Service: "lh-battle", ActiveRooms: activeRooms, LLMDirectorEnabled: llmEnabled, LLMModel: llmModel})
}

func (s *BattleServer) handleCreateRoom(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, protocol.CreateRoomResp{OK: false, Message: "method not allowed"})
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, protocol.CreateRoomResp{OK: false, Message: "read body failed"})
		return
	}
	if !protocol.VerifyBytes(s.secret, body, r.Header.Get("X-LH-Signature")) {
		writeJSON(w, http.StatusUnauthorized, protocol.CreateRoomResp{OK: false, Message: "invalid signature"})
		return
	}
	var req protocol.CreateRoomReq
	if err := json.Unmarshal(body, &req); err != nil || req.RoomID == "" || len(req.Players) == 0 || len(req.Players) > 4 || !sim.ValidPractice(req) {
		writeJSON(w, http.StatusBadRequest, protocol.CreateRoomResp{OK: false, Message: "invalid create room request"})
		return
	}

	s.mu.Lock()
	if existing, ok := s.rooms[req.RoomID]; ok {
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, protocol.CreateRoomResp{
			OK:      true,
			RoomID:  existing.engine.RoomID,
			Mode:    existing.engine.Mode,
			MapID:   existing.engine.MapID,
			Affix:   existing.engine.Affix,
			WSPath:  "/ws",
			Message: "room already active",
		})
		return
	}
	eng := sim.NewRoomEngine(req)
	rs := &roomSession{
		engine:     eng,
		conns:      make(map[string]*clientSession),
		stopCh:     make(chan struct{}),
		lastActive: time.Now(),
	}
	s.rooms[req.RoomID] = rs
	s.mu.Unlock()

	go s.runRoomLoop(rs)

	writeJSON(w, http.StatusOK, protocol.CreateRoomResp{
		OK:      true,
		RoomID:  eng.RoomID,
		Mode:    eng.Mode,
		MapID:   eng.MapID,
		Affix:   eng.Affix,
		WSPath:  "/ws",
		Message: "room created",
	})
}

func (s *BattleServer) handleWS(w http.ResponseWriter, r *http.Request) {
	ip := quota.IP(r)
	if !s.limits.Take("open/"+ip, time.Now(), 4, 24, 16) {
		w.Header().Set("Retry-After", "1")
		http.Error(w, "connection limit reached", http.StatusTooManyRequests)
		return
	}
	defer s.limits.Release("open/" + ip)
	token := r.URL.Query().Get("ticket")
	claims, err := protocol.VerifyTicket(s.secret, token, time.Now())
	if err != nil {
		http.Error(w, "unauthorized: "+err.Error(), http.StatusUnauthorized)
		return
	}
	roomID := r.URL.Query().Get("room_id")
	if roomID != "" && roomID != claims.RoomID {
		http.Error(w, "room mismatch", http.StatusForbidden)
		return
	}

	s.mu.RLock()
	rs, ok := s.rooms[claims.RoomID]
	s.mu.RUnlock()
	if !ok {
		http.Error(w, "room not found", http.StatusNotFound)
		return
	}
	if !s.limits.Take("rejoin/"+claims.UserID, time.Now(), 2, 8, 0) {
		http.Error(w, "reconnect limit reached", http.StatusTooManyRequests)
		return
	}
	conn, err := ws.Upgrade(w, r)
	if err != nil {
		return
	}

	rs.mu.Lock()
	if !rs.engine.SetConnected(claims.UserID, true) {
		rs.mu.Unlock()
		_ = conn.Close()
		return
	}
	cs := newClientSession(conn)
	prev := rs.conns[claims.UserID]
	rs.conns[claims.UserID] = cs
	rs.lastActive = time.Now()
	rs.mu.Unlock()

	// Never wait for socket I/O while the broadcast loop needs the room lock.
	if prev != nil {
		prev.close()
	}
	// Send immediate snapshot on join/reconnect.
	if raw, err := json.Marshal(rs.engine.Snapshot("snapshot")); err == nil {
		cs.enqueueLatest(raw, true)
	}

	defer func() {
		rs.mu.Lock()
		if rs.conns[claims.UserID] == cs {
			delete(rs.conns, claims.UserID)
			rs.engine.SetConnected(claims.UserID, false)
		}
		rs.mu.Unlock()
		cs.close()
	}()

	allowFrame := func() bool {
		now := time.Now()
		return s.limits.Take("frames/"+ip, now, 800, 1600, 0) &&
			s.limits.Take("commands/"+claims.UserID, now, 60, 120, 0)
	}
	for {
		msg, err := conn.ReadText(4096, allowFrame)
		if err != nil {
			return
		}
		var cmd protocol.ClientCommand
		if err := json.Unmarshal(msg, &cmd); err != nil {
			continue
		}
		rs.mu.Lock()
		if rs.conns[claims.UserID] != cs {
			rs.mu.Unlock()
			return
		}
		rs.lastActive = time.Now()
		rs.mu.Unlock()
		if cmd.Cmd == "ping" {
			if raw, err := json.Marshal(rs.engine.Snapshot("pong")); err == nil {
				cs.enqueueLatest(raw, false)
			}
			continue
		}
		rs.engine.ApplyCommand(claims.UserID, cmd)
	}
}

func (s *BattleServer) runRoomLoop(rs *roomSession) {
	ticker := time.NewTicker(time.Second / sim.TickRateHz)
	defer ticker.Stop()
	roomCtx, cancelRoom := context.WithCancel(context.Background())
	defer cancelRoom()

	for {
		select {
		case <-rs.stopCh:
			return
		case <-ticker.C:
			finished := rs.engine.Step()
			if finished {
				rs.mu.Lock()
				rs.finishedAt = time.Now()
				rs.mu.Unlock()
				s.broadcast(rs, "match_over")
				s.sendSettlementAsync(rs)
				return
			}
			// Optional non-blocking slow-brain LLM tactical director check (never blocks 20Hz simulation).
			s.maybeDispatchSlowBrain(roomCtx, rs)
			// Broadcast at 10Hz (every 2 ticks) to keep WebGL/MiniGame bandwidth lean while simulating at 20Hz.
			if rs.engine.Tick%2 == 0 {
				s.broadcast(rs, "snapshot")
			}
		}
	}
}

func (s *BattleServer) maybeDispatchSlowBrain(ctx context.Context, rs *roomSession) {
	s.mu.RLock()
	d := s.director
	s.mu.RUnlock()
	if d == nil || !d.Enabled() || !rs.engine.AllowsAdvisor() {
		return
	}
	now := time.Now()
	if !rs.lastLLMCall.IsZero() && now.Sub(rs.lastLLMCall) < d.Interval() {
		return
	}
	if d.CircuitOpen(now) || !rs.llmInFlight.CompareAndSwap(false, true) {
		return
	}
	digest := rs.engine.BuildTacticalDigest()
	if !digest.HasBots && !digest.BossActive {
		rs.llmInFlight.Store(false)
		return
	}
	rs.lastLLMCall = now
	go func() {
		defer rs.llmInFlight.Store(false)
		dir, err := d.Advise(ctx, digest)
		if err != nil {
			return
		}
		if ctx.Err() == nil {
			rs.engine.ApplyIfCurrent(digest, dir)
		}
	}()
}

func (s *BattleServer) broadcast(rs *roomSession, msgType string) {
	includeWalls := msgType != "snapshot"
	raw, err := json.Marshal(rs.engine.SnapshotWithOptions(msgType, includeWalls))
	if err != nil {
		return
	}
	critical := msgType == "match_over"
	rs.mu.Lock()
	sessions := make([]*clientSession, 0, len(rs.conns))
	for _, c := range rs.conns {
		sessions = append(sessions, c)
	}
	rs.mu.Unlock()
	for _, c := range sessions {
		c.enqueueLatest(raw, critical)
	}
}

func (s *BattleServer) sendSettlementAsync(rs *roomSession) {
	rs.settledOnce.Do(func() {
		payload, ok := rs.engine.BuildSettlementOnce()
		if !ok || rs.engine.SettlementURL == "" {
			return
		}
		go func() {
			body, err := json.Marshal(payload)
			if err != nil {
				return
			}
			sig := protocol.SignBytes(s.secret, body)
			backoffs := []time.Duration{0, 200 * time.Millisecond, 600 * time.Millisecond}
			for attempt, wait := range backoffs {
				if wait > 0 {
					time.Sleep(wait)
				}
				req, err := http.NewRequest(http.MethodPost, rs.engine.SettlementURL, bytes.NewReader(body))
				if err != nil {
					return
				}
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("X-LH-Signature", sig)
				resp, err := s.httpClient.Do(req)
				if err == nil {
					_, _ = io.Copy(io.Discard, resp.Body)
					_ = resp.Body.Close()
					if resp.StatusCode >= 200 && resp.StatusCode < 300 {
						return
					}
				}
				log.Printf("[lh-battle] settlement attempt %d/%d failed for room %s", attempt+1, len(backoffs), payload.RoomID)
			}
		}()
	})
}

func (s *BattleServer) gcLoop() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		now := time.Now()
		s.mu.Lock()
		for id, rs := range s.rooms {
			rs.mu.Lock()
			emptyIdle := len(rs.conns) == 0 && now.Sub(rs.lastActive) > 5*time.Minute
			finishedStale := !rs.finishedAt.IsZero() && now.Sub(rs.finishedAt) > 30*time.Second
			var toClose []*clientSession
			if finishedStale {
				for uid, cs := range rs.conns {
					toClose = append(toClose, cs)
					delete(rs.conns, uid)
				}
			}
			rs.mu.Unlock()
			for _, cs := range toClose {
				cs.close()
			}
			if emptyIdle || finishedStale {
				rs.closeStop()
				delete(s.rooms, id)
			}
		}
		s.mu.Unlock()
	}
}
