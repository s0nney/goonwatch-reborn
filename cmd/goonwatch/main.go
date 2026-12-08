package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"goonwatch-reborn/internal/bot"
	"goonwatch-reborn/internal/config"
	"goonwatch-reborn/internal/service"
	"goonwatch-reborn/internal/store"
)

func main() {
	cfgPath := flag.String("config", envOr("CONFIG_PATH", "config.yaml"), "path to config.yaml")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		slog.Error("startup failed", "err", err)
		os.Exit(1)
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: parseLevel(cfg.Log.Level)}))
	slog.SetDefault(log)

	if err := run(cfg, log); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(cfg config.Config, log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := os.MkdirAll(filepath.Dir(cfg.Database.Path), 0o755); err != nil {
		return err
	}
	st, err := store.Open(ctx, cfg.Database.Path)
	if err != nil {
		return err
	}
	defer st.Close()
	log.Info("database ready", "path", cfg.Database.Path)

	svc := service.New(st, time.Now, service.Options{
		MaxRanksPerHabit:  cfg.Ranks.MaxPerHabit,
		LeaderboardSize:   cfg.Leaderboard.Size,
		HistorySize:       cfg.History.Size,
		AllowSelfBackdate: cfg.Streaks.AllowSelfBackdate,
	})
	b, err := bot.New(cfg.DiscordToken, svc, cfg.Moderators.RoleIDs, log)
	if err != nil {
		return err
	}
	if err := b.Open(); err != nil {
		return err
	}
	defer b.Close()
	log.Info("goonwatch-reborn is running")

	<-ctx.Done()
	log.Info("shutting down")
	return nil
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func parseLevel(s string) slog.Level {
	switch s {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	}
	return slog.LevelInfo
}
