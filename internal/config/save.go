package config

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
)

// SavePlayer writes the values of the [player] table to the config file at
// path. It changes only the lines of speed, seek_forward_seconds and
// seek_backward_seconds (seek_seconds stays as it is): the other lines,
// comments and the order of the file stay as they are. A missing key goes
// below the [player] header, and a missing table goes at the end of the file.
// A missing file is created. An empty path writes nothing.
func SavePlayer(path string, p PlayerConfig) error {
	if path == "" {
		return nil
	}
	if s := p.Speed; math.IsNaN(s) || s < minSpeed || s > maxSpeed {
		return fmt.Errorf("player.speed is %v: it must be from %v to %v", s, minSpeed, maxSpeed)
	}
	if p.SeekForwardSeconds <= 0 || p.SeekBackwardSeconds <= 0 {
		return fmt.Errorf("player seek seconds are %d forward and %d backward: they must be more than 0",
			p.SeekForwardSeconds, p.SeekBackwardSeconds)
	}

	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	out := setPlayerValues(data, map[string]string{
		"speed":                 formatFloat(p.Speed),
		"seek_forward_seconds":  strconv.Itoa(p.SeekForwardSeconds),
		"seek_backward_seconds": strconv.Itoa(p.SeekBackwardSeconds),
	})

	// The result must still be a valid config with the new values.
	var check Config
	if _, err := toml.Decode(string(out), &check); err != nil {
		return fmt.Errorf("config after the change is not valid TOML: %w", err)
	}
	if check.Player.Speed != p.Speed || check.Player.SeekForwardSeconds != p.SeekForwardSeconds ||
		check.Player.SeekBackwardSeconds != p.SeekBackwardSeconds {
		return fmt.Errorf("config after the change has %+v, want %+v", check.Player, p)
	}
	return writeFileAtomic(path, out)
}

var tableHeader = regexp.MustCompile(`^\s*\[\s*([^\[\]]+?)\s*\]\s*(#.*)?$`)

// setPlayerValues sets the keys of values in the [player] table of data.
func setPlayerValues(data []byte, values map[string]string) []byte {
	text := string(data)
	newline := "\n"
	if strings.Contains(text, "\r\n") {
		newline = "\r\n"
	}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")

	header, end := -1, len(lines)
	for i, line := range lines {
		m := tableHeader.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		if header >= 0 {
			end = i
			break
		}
		if m[1] == "player" {
			header = i
		}
	}

	order := []string{"speed", "seek_forward_seconds", "seek_backward_seconds"}
	if header < 0 {
		for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
			lines = lines[:len(lines)-1]
		}
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, "[player]")
		for _, k := range order {
			lines = append(lines, "  "+k+" = "+values[k])
		}
		return []byte(strings.Join(lines, newline) + newline)
	}

	indent := "  "
	seen := map[string]bool{}
	for i := header + 1; i < end; i++ {
		for _, k := range order {
			re := regexp.MustCompile(`^(\s*` + regexp.QuoteMeta(k) + `\s*=\s*)([^#]*?)(\s*#.*)?$`)
			m := re.FindStringSubmatch(lines[i])
			if m == nil {
				continue
			}
			indent = m[1][:len(m[1])-len(strings.TrimLeft(m[1], " \t"))]
			lines[i] = m[1] + values[k] + m[3]
			seen[k] = true
		}
	}
	var missing []string
	for _, k := range order {
		if !seen[k] {
			missing = append(missing, indent+k+" = "+values[k])
		}
	}
	if len(missing) > 0 {
		// After the last line of the table that is not empty.
		at := end
		for at > header+1 && strings.TrimSpace(lines[at-1]) == "" {
			at--
		}
		rest := append(missing, lines[at:]...)
		lines = append(lines[:at:at], rest...)
	}
	return []byte(strings.Join(lines, newline))
}

// formatFloat writes a TOML float: 1 is "1.0", not the integer "1".
func formatFloat(v float64) string {
	s := strconv.FormatFloat(v, 'f', -1, 64)
	if !strings.ContainsAny(s, ".eE") {
		s += ".0"
	}
	return s
}

// writeFileAtomic replaces path with data through a file in the same
// directory, so a crash leaves the old file or the new one. It keeps the
// mode of an existing file.
func writeFileAtomic(path string, data []byte) error {
	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".config-*.toml")
	if err != nil {
		return err
	}
	// After the rename the temporary file is gone, and the remove fails.
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		return errors.Join(err, tmp.Close())
	}
	if err := tmp.Chmod(mode); err != nil {
		return errors.Join(err, tmp.Close())
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
