package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Thelost77/pine/internal/abs"
	"github.com/Thelost77/pine/internal/cache"
	"github.com/Thelost77/pine/internal/config"
	"github.com/Thelost77/pine/internal/ui/components"
	tea "github.com/charmbracelet/bubbletea"
)

func newSettingsTestModel(t *testing.T) (Model, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("# mine\n[player]\n  speed = 1.0\n  seek_seconds = 10\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	client := cache.NewClient(abs.NewClient("http://test", "tok"), nil)
	return NewWithPlayer(cfg, nil, client, nil, &mockPlayer{duration: 3600}), path
}

func runeKey(r rune) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}
}

func press(t *testing.T, m Model, msg tea.KeyMsg) (Model, tea.Cmd) {
	t.Helper()
	result, cmd := m.Update(msg)
	return result.(Model), cmd
}

// collectMsgs runs cmd and the commands of its batches, and returns their
// messages. A command that needs more than a second is skipped.
func collectMsgs(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(time.Second):
		return nil
	}
	if batch, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, c := range batch {
			out = append(out, collectMsgs(c)...)
		}
		return out
	}
	return []tea.Msg{msg}
}

// applySave runs cmd and gives its settingsSavedMsg to the model.
func applySave(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	for _, msg := range collectMsgs(cmd) {
		if saved, ok := msg.(settingsSavedMsg); ok {
			result, _ := m.Update(saved)
			return result.(Model)
		}
	}
	t.Fatal("no settingsSavedMsg from the command")
	return m
}

func TestSettingsOpenWithComma(t *testing.T) {
	m, _ := newSettingsTestModel(t)
	m, _ = press(t, m, runeKey(','))
	if !m.settingsVisible {
		t.Fatal("settings overlay not visible after ','")
	}
	if !strings.Contains(m.viewSettingsOverlay(), "Skip ahead") {
		t.Fatalf("overlay has no Skip ahead row:\n%s", m.viewSettingsOverlay())
	}
	m, _ = press(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.settingsVisible {
		t.Fatal("settings overlay visible after esc")
	}
}

func TestSettingsChangeSkipTimesAppliesAndSaves(t *testing.T) {
	m, path := newSettingsTestModel(t)
	m, _ = press(t, m, runeKey(','))
	// Skip back: 10 -> 5.
	m, cmd := press(t, m, runeKey('h'))
	m = applySave(t, m, cmd)
	// Skip ahead: 10 -> 15 -> 20.
	m, _ = press(t, m, runeKey('j'))
	m, cmd = press(t, m, runeKey('l'))
	m = applySave(t, m, cmd)
	m, cmd = press(t, m, tea.KeyMsg{Type: tea.KeyRight})
	m = applySave(t, m, cmd)
	if m.config.Player.SeekBackwardSeconds != 5 || m.config.Player.SeekForwardSeconds != 20 {
		t.Fatalf("backward %d, forward %d, want 5 and 20", m.config.Player.SeekBackwardSeconds, m.config.Player.SeekForwardSeconds)
	}
	if fwd, back := m.mprisState.SkipSeek(); fwd != 20 || back != 5 {
		t.Fatalf("MPRIS skip = %v/%v, want 20/5", fwd, back)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "# mine\n[player]\n  speed = 1.0\n  seek_seconds = 10\n  seek_forward_seconds = 20\n  seek_backward_seconds = 5\n") {
		t.Fatalf("config file:\n%s", data)
	}
	if !strings.HasPrefix(m.settingsStatus, "Saved to ") {
		t.Fatalf("status = %q", m.settingsStatus)
	}
}

func TestSettingsChangeSpeedSetsPlayerSpeed(t *testing.T) {
	m, path := newSettingsTestModel(t)
	m, _ = press(t, m, runeKey(','))
	m, _ = press(t, m, runeKey('k')) // wraps from the first row to Speed
	m, cmd := press(t, m, runeKey('l'))
	if m.config.Player.Speed != 1.05 || m.player.Speed != 1.05 {
		t.Fatalf("config speed %v, player speed %v, want 1.05", m.config.Player.Speed, m.player.Speed)
	}
	m = applySave(t, m, cmd)
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Player.Speed != 1.05 {
		t.Fatalf("saved speed = %v, want 1.05", cfg.Player.Speed)
	}
	_ = m
}

func TestSettingsSwallowsOtherKeys(t *testing.T) {
	m, _ := newSettingsTestModel(t)
	m, _ = press(t, m, runeKey(','))
	m, cmd := press(t, m, runeKey('R'))
	if cmd != nil || !m.settingsVisible {
		t.Fatalf("R behind the overlay: cmd %v, visible %v", cmd != nil, m.settingsVisible)
	}
	// q closes the overlay; it does not quit pine.
	m, cmd = press(t, m, runeKey('q'))
	if cmd != nil || m.settingsVisible {
		t.Fatalf("q: cmd %v, visible %v", cmd != nil, m.settingsVisible)
	}
}

func TestSettingsSaveErrorShowsBanner(t *testing.T) {
	m, _ := newSettingsTestModel(t)
	m.settingsVisible = true
	result, _ := m.Update(settingsSavedMsg{err: os.ErrPermission})
	m = result.(Model)
	if !m.err.HasError() {
		t.Fatal("no error banner after a failed save")
	}
}

func TestSettingsFromPalette(t *testing.T) {
	m, _ := newSettingsTestModel(t)
	result, _ := m.handlePaletteAction(components.ActionOpenSettings, "", "", "", nil)
	if !result.settingsVisible {
		t.Fatal("palette action did not open the settings")
	}
}

func TestStepChoice(t *testing.T) {
	tests := []struct{ cur, dir, want int }{
		{10, 1, 15}, {10, -1, 5}, {5, -1, 5}, {120, 1, 120},
		{12, 1, 15}, {12, -1, 10}, {200, -1, 120}, {200, 1, 200}, {1, -1, 1},
	}
	for _, tt := range tests {
		if got := stepChoice(seekChoices, tt.cur, tt.dir); got != tt.want {
			t.Errorf("stepChoice(%d, %d) = %d, want %d", tt.cur, tt.dir, got, tt.want)
		}
	}
}

func TestStepSpeed(t *testing.T) {
	tests := []struct {
		cur  float64
		dir  int
		want float64
	}{
		{1.0, 1, 1.05}, {1.0, -1, 0.95}, {1.25, 1, 1.3}, {1.33, 1, 1.35}, {1.33, -1, 1.3},
		{3.0, 1, 3.0}, {0.5, -1, 0.5}, {5.0, -1, 3.0}, {0.2, 1, 0.5},
	}
	for _, tt := range tests {
		if got := stepSpeed(tt.cur, tt.dir); got != tt.want {
			t.Errorf("stepSpeed(%v, %d) = %v, want %v", tt.cur, tt.dir, got, tt.want)
		}
	}
}

func TestHintsSplitPlayerKeysOntoSecondLine(t *testing.T) {
	m := newTestModelAuthenticated()
	m.width = 160
	if h := m.viewHints(); strings.Contains(h, "\n") || !strings.Contains(h, ", settings") {
		t.Fatalf("hints with nothing playing = %q, want one line with ', settings'", h)
	}
	m.sessionID = "sess-123"
	m.player.Playing = true
	m.config.Player.SeekBackwardSeconds = 10
	m.config.Player.SeekForwardSeconds = 30
	lines := strings.Split(m.viewHints(), "\n")
	if len(lines) != 2 {
		t.Fatalf("hints while playing have %d lines, want 2", len(lines))
	}
	if strings.Contains(lines[0], "pause") || !strings.Contains(lines[1], "pause") || !strings.Contains(lines[1], "−10s/+30s") {
		t.Fatalf("player keys not on the second line:\n%s", strings.Join(lines, "\n"))
	}
}

func TestSeekKeysUseTheirDirection(t *testing.T) {
	for _, tt := range []struct {
		key  rune
		want float64
	}{{'l', 130}, {'h', 95}} {
		mp := &mockPlayer{position: 100, duration: 3600}
		cfg := config.Default()
		cfg.Player.SeekForwardSeconds = 30
		cfg.Player.SeekBackwardSeconds = 5
		client := cache.NewClient(abs.NewClient("http://test", "tok"), nil)
		m := NewWithPlayer(cfg, nil, client, nil, mp)
		m.screen = ScreenHome
		m.sessionID = "sess-abc"
		m.itemID = "item-001"
		m.player.Playing = true
		m.player.Position = 100
		m.player.Duration = 3600
		m, cmd := press(t, m, runeKey(tt.key))
		collectMsgs(cmd)
		mp.mu.Lock()
		got := mp.position
		mp.mu.Unlock()
		if got != tt.want {
			t.Errorf("%c from 100 s: player at %v, want %v", tt.key, got, tt.want)
		}
		_ = m
	}
}
