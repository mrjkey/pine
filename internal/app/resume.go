package app

import (
	"context"
	"math"
	"time"

	"github.com/Thelost77/pine/internal/logger"
	"github.com/Thelost77/pine/internal/player"
	tea "github.com/charmbracelet/bubbletea"
)

// resumeCheckTimeout is the longest time that a resume waits for the position
// of the server. After it, pine plays from its own position.
const resumeCheckTimeout = 3 * time.Second

// setPlaying pauses or resumes the active item. A different device can change
// the position on the server while pine is paused. A play from the old position
// of pine then overwrites the newer position. So a resume reads the position of
// the server first, and the player starts in handleResumeChecked.
func (m Model) setPlaying(playing bool) (Model, tea.Cmd) {
	m.player.Playing = playing
	m.resumeChecking = false
	m.syncMprisState()

	if playing && m.client != nil && !m.positionChosen {
		m.resumeChecking = true
		m.resumeCheck++
		return m, tea.Batch(m.mprisPlayPauseCmd(), m.resumeCheckCmd())
	}
	if playing {
		m.positionChosen = false
	}
	if m.mpv == nil {
		return m, m.mprisPlayPauseCmd()
	}
	return m, tea.Batch(m.mprisPlayPauseCmd(), player.SetPauseCmd(m.mpv, !playing))
}

// resumeCheckCmd reads the position of the active item from the server.
func (m Model) resumeCheckCmd() tea.Cmd {
	client := m.client
	itemID := m.itemID
	episodeID := m.episodeID
	msg := ResumeCheckedMsg{Check: m.resumeCheck, Generation: m.playGeneration}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), resumeCheckTimeout)
		defer cancel()
		progress, err := client.GetMediaProgress(ctx, itemID, episodeID)
		if err != nil {
			msg.Err = err
			return msg
		}
		msg.Position = progress.CurrentTime
		return msg
	}
}

// handleResumeChecked starts the player after the check of a resume. If a
// different device changed the position on the server, it moves the player to
// that position first.
func (m Model) handleResumeChecked(msg ResumeCheckedMsg) (Model, tea.Cmd) {
	if !m.resumeChecking || msg.Check != m.resumeCheck || msg.Generation != m.playGeneration || !m.isPlaying() {
		return m, nil
	}
	m.resumeChecking = false
	chosen := m.positionChosen
	m.positionChosen = false
	if m.mpv == nil {
		return m, nil
	}
	resumeCmd := player.SetPauseCmd(m.mpv, false)

	if msg.Err != nil {
		logger.Warn("resume: no position from the server, playing from the position of pine", "itemID", m.itemID, "episodeID", m.episodeID, "position", m.player.Position, "err", msg.Err)
		return m, resumeCmd
	}
	if chosen || !m.changedElsewhere(msg.Position) {
		return m, resumeCmd
	}

	logger.Info("resume: the position changed on a different device", "itemID", m.itemID, "episodeID", m.episodeID, "from", m.player.Position, "to", msg.Position)
	// The server has this position, so a close of the session in a restart
	// does not send the old one.
	m.player.Position = msg.Position
	m.lastSyncPos = msg.Position
	m.lastSentPos = msg.Position
	generation := m.playGeneration
	m, seekCmd := m.seekToBookGlobalPosition(msg.Position)
	m.positionChosen = false
	if m.playGeneration != generation {
		// The position is in another file: the restart starts a new player,
		// which plays.
		return m, seekCmd
	}
	return m, tea.Sequence(seekCmd, resumeCmd)
}

// changedElsewhere returns true if the server has a position that pine did not
// send and that is not the position of the player.
func (m Model) changedElsewhere(serverPos float64) bool {
	for _, known := range []float64{m.lastSyncPos, m.lastSentPos, m.player.Position} {
		if math.Abs(serverPos-known) < syncMinChange {
			return false
		}
	}
	return true
}
