package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoad(t *testing.T) {
	t.Setenv("DISCORD_TOKEN", "abc")
	c, err := Load(write(t, "leaderboard:\n  size: 5\nmoderators:\n  role_ids: [\"123\"]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Leaderboard.Size != 5 || c.Ranks.MaxPerHabit != 10 || c.RoleIDs() != 1 || c.DiscordToken != "abc" {
		t.Fatalf("%+v", c)
	}
	if _, err := Load(write(t, "")); err != nil {
		t.Fatalf("empty file should use defaults: %v", err)
	}
}

func (c Config) RoleIDs() int { return len(c.Moderators.RoleIDs) }

func TestLoadErrors(t *testing.T) {
	t.Setenv("DISCORD_TOKEN", "")
	_, err := Load(write(t, ""))
	if err == nil || !strings.Contains(err.Error(), "DISCORD_TOKEN") {
		t.Fatalf("want token error, got %v", err)
	}
	t.Setenv("DISCORD_TOKEN", "abc")
	if _, err := Load(write(t, "ranks:\n  max_per_habbit: 3\n")); err == nil {
		t.Fatal("unknown keys (typos) should be rejected")
	}
	if _, err := Load(write(t, "ranks:\n  max_per_habit: 0\n")); err == nil {
		t.Fatal("invalid value should be rejected")
	}
}
