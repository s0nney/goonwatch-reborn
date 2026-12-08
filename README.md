# goonwatch-reborn

A Discord habit tracker for a small community. Anyone can create a public habit, anyone can adopt it, and every habit has its own leaderboard and creator-defined rank names. Data is kept per server; days roll over at 00:00 UTC.

## Setup

1. **Create the bot** at <https://discord.com/developers/applications> → New Application → *Bot* → Reset Token, and copy the token. No privileged intents are needed.
2. **Invite it**: *OAuth2 → URL Generator*, scopes `bot` + `applications.commands`, permissions *Send Messages* and *Embed Links*. Open the URL and pick your server.
3. **Configure**:
   ```sh
   cp .env.example .env      # put DISCORD_TOKEN=... in it
   $EDITOR config.yaml       # optional: moderator role IDs, sizes, log level
   ```
4. **Run**: `make up`, then `make logs` to watch it connect. Slash commands appear in the server within seconds.

## Make commands

| Command | What it does |
|---|---|
| `make up` | Build if needed and start in the background |
| `make down` | Stop and remove the container (data kept) |
| `make restart` | Restart (picks up `config.yaml` changes) |
| `make update` | `git pull` (if a git repo), rebuild, redeploy |
| `make logs` | Follow logs |
| `make status` | Container status |
| `make build` | Build the image only |
| `make test` | Run the Go tests in a container |
| `make backup` | Back up all data (`data/` + `config.yaml`) to `backups/goonwatch-<time>.tar.gz` (stops the bot for a few seconds if running) |
| `make backups` | List backups, newest first |
| `make restore` | Restore the newest backup, or `make restore BACKUP=backups/<file>.tar.gz`. Asks for confirmation (`FORCE=1` skips it). Current data is moved to `backups/pre-restore-<time>/`, not deleted |

Data lives in `./data/goonwatch.db` (SQLite). Backups don't include `.env`, so keep your token somewhere safe separately.

## How tracking works

Each person picks a mode when adopting a habit, and can switch any time with `/habit mode` (the streak is kept).

**Already doing a habit?** Backdate it so every day since counts: `/habit adopt NoFap auto start:2026-07-01`, or for a habit you already track, `/habit since NoFap 2026-07-01`. Backdates show in `/history`. Server owners can turn self-backdating off with `streaks.allow_self_backdate: false` in `config.yaml`; moderators can always use `/streak set`.

- **Manual**: `/log` once per UTC day, with an optional note. Logging on consecutive days builds the streak; missing a day breaks it (shown in history as a missed day).
- **Auto**: the streak counts up by itself, one per completed day.
- **Relapse**: `/relapse` works in both modes: it burns the streak and leaves a relapse mark in history. The new streak starts the next day.

Streaks count completed days: an auto habit adopted today shows 0 today and 1 tomorrow; a manual habit shows 1 after your first log.

**Ranks**: the habit's creator sets up to 10 rank names at day thresholds (`/rank set`). Your rank is the highest one your current streak has reached.

**Moderators** (members with *Manage Server*, or a role listed in `config.yaml`) can set anyone's streak, including their own, with `/streak set` using `days` or a `start` date, and optionally correct `best`. Every adjustment appears in `/history` with who made it and the before/after values. Mods can also edit, delete, or transfer any habit.

## Commands

| Command | Who |
|---|---|
| `/habit create` `adopt` `leave` `mode` `since` `info` | anyone |
| `/habit rename` `edit` `delete` | creator or mod |
| `/habit transfer` | mod |
| `/habits`, `/leaderboard`, `/history`, `/streak view` | anyone |
| `/log`, `/relapse` | trackers |
| `/rank set` | habit creator |
| `/rank delete` | habit creator or mod |
| `/streak set` | mod |
| `/helpwatch` | anyone (lists all commands; only you see it) |

## Development

```sh
go test ./...                       # or: make test
go run ./cmd/goonwatch -config ./config.yaml   # needs DISCORD_TOKEN set and a writable database.path
```

Layout: `internal/tracker` (pure streak rules), `internal/store` (SQLite + embedded migrations), `internal/service` (use cases, permissions), `internal/bot` (Discord commands and embeds), `cmd/goonwatch` (wiring). Design: `docs/superpowers/specs/2026-12-07-goonwatch-reborn-design.md`.
