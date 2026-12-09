package app

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/Thelost77/pine/internal/config"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// The settings overlay (",") changes the [player] values of config.toml
// from inside pine. A change applies at once and is saved to the file.

type settingsField int

const (
	settingSkipBack settingsField = iota
	settingSkipForward
	settingSpeed
	numSettings
)

// seekChoices are the skip times that the overlay offers, in seconds.
var seekChoices = []int{5, 10, 15, 20, 30, 45, 60, 90, 120}

// The speed range and step of the overlay. The config accepts more
// (0.1 to 100); a value outside this range moves into it on the first change.
const (
	settingsMinSpeed  = 0.5
	settingsMaxSpeed  = 3.0
	settingsSpeedStep = 0.05
)

// settingsSavedMsg is the result of the write of config.toml.
type settingsSavedMsg struct {
	err error
}

func (m *Model) openSettings() {
	m.settingsVisible = true
	m.settingsIndex = 0
	m.settingsStatus = ""
}

func (m *Model) closeSettings() {
	m.settingsVisible = false
}

// handleSettingsKey handles each key while the overlay is open. ctrl+c and
// the help key are handled before. Other keys do nothing, so that a key of
// the player does not act behind the overlay.
func (m Model) handleSettingsKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "j", "down", "tab":
		m.settingsIndex = (m.settingsIndex + 1) % int(numSettings)
		return m, nil
	case "k", "up", "shift+tab":
		m.settingsIndex = (m.settingsIndex + int(numSettings) - 1) % int(numSettings)
		return m, nil
	case "l", "right", "+", "=":
		return m.changeSetting(1)
	case "h", "left", "-":
		return m.changeSetting(-1)
	case "esc", ",", "q", m.config.Keybinds.Back:
		m.closeSettings()
		return m, nil
	}
	return m, nil
}

// changeSetting moves the selected setting one step up (dir 1) or down
// (dir -1), applies it, and saves config.toml.
func (m Model) changeSetting(dir int) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd
	switch settingsField(m.settingsIndex) {
	case settingSkipBack:
		m.config.Player.SeekBackwardSeconds = stepChoice(seekChoices, m.config.Player.SeekBackwardSeconds, dir)
	case settingSkipForward:
		m.config.Player.SeekForwardSeconds = stepChoice(seekChoices, m.config.Player.SeekForwardSeconds, dir)
	case settingSpeed:
		speed := stepSpeed(m.config.Player.Speed, dir)
		m.config.Player.Speed = speed
		// The speed also applies now: the overlay sets the speed that plays
		// and the speed of the next start.
		var cmd tea.Cmd
		m, cmd = m.setSpeed(speed)
		cmds = append(cmds, cmd)
	}
	// MPRIS Next and Previous (media keys, waybar) read the skip amounts
	// from the shared state.
	m.syncMprisState()
	m.settingsStatus = "Saving…"
	path, player := m.config.Path, m.config.Player
	cmds = append(cmds, func() tea.Msg {
		return settingsSavedMsg{err: config.SavePlayer(path, player)}
	})
	return m, tea.Batch(cmds...)
}

func (m Model) handleSettingsSaved(msg settingsSavedMsg) (tea.Model, tea.Cmd) {
	switch {
	case msg.err != nil:
		m.settingsStatus = ""
		cmd := m.err.SetError(fmt.Errorf("save settings: %w", msg.err))
		m.propagateSize()
		return m, cmd
	case m.config.Path == "":
		m.settingsStatus = "Applied (no config file: not saved)"
	default:
		m.settingsStatus = "Saved to " + shortPath(m.config.Path)
	}
	return m, nil
}

// stepChoice returns the next choice above (dir 1) or below (dir -1) cur.
// A cur that is not a choice moves to the nearest choice in that direction.
func stepChoice(choices []int, cur, dir int) int {
	if dir > 0 {
		for _, c := range choices {
			if c > cur {
				return c
			}
		}
		return max(cur, choices[len(choices)-1])
	}
	for i := len(choices) - 1; i >= 0; i-- {
		if choices[i] < cur {
			return choices[i]
		}
	}
	return min(cur, choices[0])
}

// stepSpeed moves speed by settingsSpeedStep within the range of the
// overlay, on the grid of the step.
func stepSpeed(speed float64, dir int) float64 {
	steps := speed / settingsSpeedStep
	if dir > 0 {
		steps = math.Floor(steps+1e-9) + 1
	} else {
		steps = math.Ceil(steps-1e-9) - 1
	}
	next := math.Round(steps*settingsSpeedStep*100) / 100
	return min(max(next, settingsMinSpeed), settingsMaxSpeed)
}

// formatSpeed writes 1 as "1.0×" and 1.25 as "1.25×".
func formatSpeed(s float64) string {
	text := strconv.FormatFloat(s, 'f', -1, 64)
	if !strings.Contains(text, ".") {
		text += ".0"
	}
	return text + "×"
}

func shortPath(p string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" && strings.HasPrefix(p, home) {
		return "~" + strings.TrimPrefix(p, home)
	}
	return p
}

func (m Model) viewSettingsOverlay() string {
	if !m.settingsVisible {
		return ""
	}
	rows := []struct {
		label, value, help string
	}{
		{"Skip back", fmt.Sprintf("%d s", m.config.Player.SeekBackwardSeconds),
			fmt.Sprintf("how far %s jumps back", m.config.Keybinds.SeekBackward)},
		{"Skip ahead", fmt.Sprintf("%d s", m.config.Player.SeekForwardSeconds),
			fmt.Sprintf("how far %s jumps ahead", m.config.Keybinds.SeekForward)},
		{"Speed", formatSpeed(m.config.Player.Speed), "now, and when pine starts"},
	}

	lines := []string{
		m.styles.Title.PaddingBottom(0).Render("Settings"),
		m.styles.Muted.Render("j/k select • h/l change • esc close"),
		"",
	}
	for i, r := range rows {
		value := "‹ " + r.value + " ›"
		label := fmt.Sprintf("%-10s", r.label)
		if i == m.settingsIndex {
			lines = append(lines, m.styles.Selected.Render("› "+label+"  "+value))
		} else {
			// The Selected style pads one space on each side.
			lines = append(lines, "   "+label+"  "+value)
		}
		lines = append(lines, m.styles.Muted.Render("   "+strings.Repeat(" ", 10)+"  "+r.help))
	}
	if m.settingsStatus != "" {
		lines = append(lines, "", m.styles.Muted.Render(m.settingsStatus))
	}
	return m.styles.Border.Render(lipgloss.JoinVertical(lipgloss.Left, lines...))
}
