package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Thelost77/pine/internal/abs"
	"github.com/Thelost77/pine/internal/cache"
	"github.com/Thelost77/pine/internal/config"
	"github.com/Thelost77/pine/internal/mpris"
	"github.com/Thelost77/pine/internal/player"
	tea "github.com/charmbracelet/bubbletea"
)

// resumeServer is a server with one position. It records the positions that
// pine sends.
type resumeServer struct {
	mu       sync.Mutex
	position float64
	status   int
	paths    []string
	sent     []float64
}

func (s *resumeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.paths = append(s.paths, r.Method+" "+r.URL.Path)
	if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/me/progress/") {
		if s.status != 0 {
			w.WriteHeader(s.status)
			return
		}
		_ = json.NewEncoder(w).Encode(abs.MediaProgressWithBookmarks{CurrentTime: s.position})
		return
	}
	if strings.HasSuffix(r.URL.Path, "/play") {
		_ = json.NewEncoder(w).Encode(abs.PlaySession{
			ID:          "sess-2",
			CurrentTime: s.position,
			AudioTracks: []abs.AudioTrack{
				{ContentURL: "/1.mp3", Duration: 1000},
				{ContentURL: "/2.mp3", StartOffset: 1000, Duration: 1000},
			},
		})
		return
	}
	var body struct {
		CurrentTime *float64 `json:"currentTime"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if body.CurrentTime != nil {
		s.sent = append(s.sent, *body.CurrentTime)
	}
	_, _ = w.Write([]byte("{}"))
}

// newPausedModel returns a model that is paused at 100 s, the position that
// the server had at the last sync. The server now has the position serverPos.
func newPausedModel(t *testing.T, serverPos float64) (Model, *mockPlayer, *resumeServer) {
	t.Helper()
	state := &resumeServer{position: serverPos}
	srv := httptest.NewServer(state)
	t.Cleanup(srv.Close)
	mp := &mockPlayer{paused: true, position: 100, duration: 1000}
	m := NewWithPlayer(config.Default(), nil, cache.NewClient(abs.NewClient(srv.URL, "t"), nil), nil, mp)
	m.sessionID = "sess-1"
	m.itemID = "item-1"
	m.player.Title = "A Book"
	m.player.Position = 100
	m.player.Duration = 2000
	m.trackDuration = 1000
	m.lastSyncPos = 100
	m.lastSentPos = 100
	return m, mp, state
}

// resume presses play, gives the answer of the server to the model, and runs
// the commands that follow.
func resume(t *testing.T, m Model, input tea.Msg) (Model, tea.Cmd) {
	t.Helper()
	res, cmd := m.Update(input)
	m = res.(Model)
	if !m.player.Playing {
		t.Fatal("the resume must show a player that plays")
	}
	return feedCmdWithin(m, cmd, slowCmdWait)
}

func TestResumeMovesToNewerServerPosition(t *testing.T) {
	inputs := map[string]tea.Msg{
		"key":         tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}},
		"mpris play":  mpris.PlayMsg{},
		"mpris click": mpris.PlayPauseMsg{},
	}
	for name, input := range inputs {
		t.Run(name, func(t *testing.T) {
			m, mp, _ := newPausedModel(t, 700)
			m, cmd := resume(t, m, input)
			runCmdToEnd(cmd)
			if m.player.Position != 700 || mp.position != 700 {
				t.Errorf("position = %v, player = %v, want 700", m.player.Position, mp.position)
			}
			if mp.paused {
				t.Error("the player must play")
			}
			if m.hasUnsyncedProgress() {
				t.Error("the server has the position, so there is nothing to sync")
			}
		})
	}
}

func TestResumeReadsTheEpisode(t *testing.T) {
	m, _, state := newPausedModel(t, 700)
	m.episodeID = "ep-1"
	resume(t, m, mpris.PlayMsg{})
	if len(state.paths) != 1 || state.paths[0] != "GET /api/me/progress/item-1/ep-1" {
		t.Errorf("requests = %v", state.paths)
	}
}

func TestResumeKeepsPosition(t *testing.T) {
	tests := map[string]struct {
		server float64
		setup  func(m *Model, s *resumeServer)
		want   float64
	}{
		"server has the same position": {server: 100, want: 100},
		"skip while paused, server not changed": {server: 100, want: 130, setup: func(m *Model, _ *resumeServer) {
			*m, _ = m.handleSeek(30)
		}},
		"sync with no answer yet": {server: 110, want: 130, setup: func(m *Model, _ *resumeServer) {
			m.lastSentPos = 110
			m.player.Position = 130
		}},
		"jump while paused": {server: 700, want: 400, setup: func(m *Model, _ *resumeServer) {
			*m, _ = m.seekToBookGlobalPosition(400)
		}},
		"server error": {server: 700, want: 100, setup: func(_ *Model, s *resumeServer) {
			s.status = http.StatusInternalServerError
		}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			m, mp, state := newPausedModel(t, tt.server)
			if tt.setup != nil {
				tt.setup(&m, state)
			}
			m, cmd := resume(t, m, mpris.PlayMsg{})
			runCmdToEnd(cmd)
			if m.player.Position != tt.want {
				t.Errorf("position = %v, want %v", m.player.Position, tt.want)
			}
			if mp.paused {
				t.Error("the player must play")
			}
		})
	}
}

// A skip from an old position does not win over a newer server position.
func TestResumeAfterSkipTakesNewerServerPosition(t *testing.T) {
	m, _, _ := newPausedModel(t, 700)
	m, _ = m.handleSeek(30)
	m, _ = resume(t, m, mpris.PlayMsg{})
	if m.player.Position != 700 {
		t.Errorf("position = %v, want 700", m.player.Position)
	}
}

// The newer position is in the second file: the restart must not send the old
// position to the server.
func TestResumeInAnotherTrack(t *testing.T) {
	m, _, state := newPausedModel(t, 1500)
	m, _ = m.handleSeek(30)
	m, cmd := resume(t, m, mpris.PlayMsg{})
	m, _ = feedCmdWithin(m, cmd, slowCmdWait)
	if m.sessionID != "sess-2" || m.player.Position != 1500 || !m.player.Playing {
		t.Errorf("session = %q, position = %v, playing = %v", m.sessionID, m.player.Position, m.player.Playing)
	}
	if len(state.sent) != 0 {
		t.Errorf("sent positions = %v, want none", state.sent)
	}
}

func TestResumeCheckInProgress(t *testing.T) {
	m, mp, state := newPausedModel(t, 700)
	m, _ = m.handleSeek(30)
	m, _ = m.setPlaying(true)
	stale := ResumeCheckedMsg{Check: m.resumeCheck, Generation: m.playGeneration, Position: 700}

	// The player is still paused, and the footer must not flicker.
	m.seekPending = false
	m, _ = m.handlePositionMsg(player.PositionMsg{Position: 130, Paused: true, Generation: m.playGeneration})
	if !m.player.Playing {
		t.Error("a position tick must not show a pause during the check")
	}
	m, _ = m.handleSyncTick(SyncTickMsg{Generation: m.playGeneration})
	if m.lastSentPos != 100 || len(state.sent) != 0 {
		t.Error("no sync must go out during the check")
	}

	// A pause during the check wins.
	m, cmd := m.setPlaying(false)
	runCmdToEnd(cmd)
	m, cmd = m.handleResumeChecked(stale)
	if cmd != nil || m.player.Playing || m.player.Position != 130 || !mp.paused {
		t.Error("an answer after a pause must do nothing")
	}
}
