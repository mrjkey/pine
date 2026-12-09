package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func readConfig(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestSavePlayerChangesOnlyThePlayerValues(t *testing.T) {
	path := writeConfig(t, `device_name = "host (Pine)"
device_id = "pine-host-1"

# my player settings
[player]
  speed = 1.0 # comfortable
  seek_seconds = 10

[keybinds]
  speed_up = "="
`)
	if err := SavePlayer(path, PlayerConfig{Speed: 1.25, SeekSeconds: 30}); err != nil {
		t.Fatal(err)
	}
	want := `device_name = "host (Pine)"
device_id = "pine-host-1"

# my player settings
[player]
  speed = 1.25 # comfortable
  seek_seconds = 30

[keybinds]
  speed_up = "="
`
	if got := readConfig(t, path); got != want {
		t.Fatalf("file after SavePlayer:\n%s\nwant:\n%s", got, want)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Player.Speed != 1.25 || cfg.Player.SeekSeconds != 30 || cfg.Keybinds.SpeedUp != "=" {
		t.Fatalf("Load after SavePlayer: %+v %+v", cfg.Player, cfg.Keybinds)
	}
}

func TestSavePlayerAddsMissingKey(t *testing.T) {
	path := writeConfig(t, "[player]\n  speed = 1.5\n\n[theme]\n  accent = \"#fff\"\n")
	if err := SavePlayer(path, PlayerConfig{Speed: 1.5, SeekSeconds: 15}); err != nil {
		t.Fatal(err)
	}
	got := readConfig(t, path)
	if !strings.Contains(got, "[player]\n  seek_seconds = 15\n  speed = 1.5\n") {
		t.Fatalf("missing key not added below the header:\n%s", got)
	}
	if !strings.Contains(got, "[theme]\n  accent = \"#fff\"") {
		t.Fatalf("theme table changed:\n%s", got)
	}
}

func TestSavePlayerAddsMissingTable(t *testing.T) {
	path := writeConfig(t, "device_id = \"x\"\n\n[theme]\n  accent = \"#fff\"\n\n")
	if err := SavePlayer(path, PlayerConfig{Speed: 2, SeekSeconds: 10}); err != nil {
		t.Fatal(err)
	}
	want := "device_id = \"x\"\n\n[theme]\n  accent = \"#fff\"\n\n[player]\n  speed = 2.0\n  seek_seconds = 10\n"
	if got := readConfig(t, path); got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
}

func TestSavePlayerCreatesMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.toml")
	if err := SavePlayer(path, PlayerConfig{Speed: 1, SeekSeconds: 30}); err != nil {
		t.Fatal(err)
	}
	if got, want := readConfig(t, path), "[player]\n  speed = 1.0\n  seek_seconds = 30\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSavePlayerIgnoresKeysOfOtherTables(t *testing.T) {
	path := writeConfig(t, "[other]\n  speed = 9.0\n\n[player]\n  speed = 1.0\n  seek_seconds = 10\n")
	if err := SavePlayer(path, PlayerConfig{Speed: 1.5, SeekSeconds: 10}); err != nil {
		t.Fatal(err)
	}
	got := readConfig(t, path)
	if !strings.Contains(got, "[other]\n  speed = 9.0") || !strings.Contains(got, "[player]\n  speed = 1.5") {
		t.Fatalf("wrong table changed:\n%s", got)
	}
}

func TestSavePlayerKeepsCRLF(t *testing.T) {
	path := writeConfig(t, "[player]\r\n  speed = 1.0\r\n  seek_seconds = 10\r\n")
	if err := SavePlayer(path, PlayerConfig{Speed: 1, SeekSeconds: 20}); err != nil {
		t.Fatal(err)
	}
	if got, want := readConfig(t, path), "[player]\r\n  speed = 1.0\r\n  seek_seconds = 20\r\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSavePlayerKeepsFileMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no Unix file modes")
	}
	path := writeConfig(t, "[player]\n  speed = 1.0\n  seek_seconds = 10\n")
	if err := SavePlayer(path, PlayerConfig{Speed: 1, SeekSeconds: 20}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestSavePlayerRejectsInvalidValues(t *testing.T) {
	path := writeConfig(t, "[player]\n  speed = 1.0\n  seek_seconds = 10\n")
	for _, p := range []PlayerConfig{{Speed: 0, SeekSeconds: 10}, {Speed: 1, SeekSeconds: 0}} {
		if err := SavePlayer(path, p); err == nil {
			t.Errorf("SavePlayer(%+v) = nil, want an error", p)
		}
	}
	if got := readConfig(t, path); got != "[player]\n  speed = 1.0\n  seek_seconds = 10\n" {
		t.Fatalf("file changed after a rejected value: %q", got)
	}
}

func TestSavePlayerWithEmptyPathWritesNothing(t *testing.T) {
	if err := SavePlayer("", PlayerConfig{Speed: 1, SeekSeconds: 10}); err != nil {
		t.Fatal(err)
	}
}

func TestLoadSetsPath(t *testing.T) {
	path := writeConfig(t, "[player]\n  speed = 1.0\n  seek_seconds = 10\n")
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Path != path {
		t.Fatalf("Path = %q, want %q", cfg.Path, path)
	}
}
