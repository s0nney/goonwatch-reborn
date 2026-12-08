// Package config loads application settings from config.yaml and secrets from the environment.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Database struct {
		Path string `yaml:"path"`
	} `yaml:"database"`
	Moderators struct {
		RoleIDs []string `yaml:"role_ids"`
	} `yaml:"moderators"`
	Ranks struct {
		MaxPerHabit int `yaml:"max_per_habit"`
	} `yaml:"ranks"`
	Streaks struct {
		// AllowSelfBackdate lets members set their own streak start date.
		AllowSelfBackdate bool `yaml:"allow_self_backdate"`
	} `yaml:"streaks"`
	Leaderboard struct {
		Size int `yaml:"size"`
	} `yaml:"leaderboard"`
	History struct {
		Size int `yaml:"size"`
	} `yaml:"history"`
	Log struct {
		Level string `yaml:"level"`
	} `yaml:"log"`

	// DiscordToken comes from the DISCORD_TOKEN environment variable (.env), never from the YAML file.
	DiscordToken string `yaml:"-"`
}

// Default returns a config with every setting at its default value.
func Default() Config {
	var c Config
	c.Database.Path = "/data/goonwatch.db"
	c.Ranks.MaxPerHabit = 10
	c.Streaks.AllowSelfBackdate = true
	c.Leaderboard.Size = 15
	c.History.Size = 15
	c.Log.Level = "info"
	return c
}

// Load reads the YAML file at path on top of the defaults, reads DISCORD_TOKEN, and validates.
func Load(path string) (Config, error) {
	c := Default()
	raw, err := os.ReadFile(path)
	if err != nil {
		return c, fmt.Errorf("reading config %s: %w", path, err)
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil && !errors.Is(err, io.EOF) { // empty file -> defaults
		return c, fmt.Errorf("parsing config %s: %w", path, err)
	}
	c.DiscordToken = strings.TrimSpace(os.Getenv("DISCORD_TOKEN"))
	return c, c.Validate()
}

func (c Config) Validate() error {
	var problems []string
	if c.DiscordToken == "" {
		problems = append(problems, "DISCORD_TOKEN is not set (put it in .env)")
	}
	if c.Database.Path == "" {
		problems = append(problems, "database.path must not be empty")
	}
	if c.Ranks.MaxPerHabit < 1 || c.Ranks.MaxPerHabit > 25 {
		problems = append(problems, "ranks.max_per_habit must be between 1 and 25")
	}
	if c.Leaderboard.Size < 1 || c.Leaderboard.Size > 50 {
		problems = append(problems, "leaderboard.size must be between 1 and 50")
	}
	if c.History.Size < 1 || c.History.Size > 50 {
		problems = append(problems, "history.size must be between 1 and 50")
	}
	switch c.Log.Level {
	case "debug", "info", "warn", "error":
	default:
		problems = append(problems, "log.level must be one of debug, info, warn, error")
	}
	if len(problems) > 0 {
		return fmt.Errorf("invalid config: %s", strings.Join(problems, "; "))
	}
	return nil
}
