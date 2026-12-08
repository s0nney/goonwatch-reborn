# goonwatch-reborn — Design

Date: 2026-12-07

## Intent

A Discord bot for one small community to publicly track habits together. Anyone creates a habit; anyone can adopt it and track it; every habit has a leaderboard and creator-defined rank names. The point is shared accountability: everything is public within the server.

## Goals

- Create public habits; any member can adopt any habit.
- Two tracking modes, chosen **per person per habit**:
  - **Manual** — user logs once per UTC day (optional note). Consecutive days build a streak; a missed day breaks it.
  - **Auto** — streak counts up on its own until the user runs `/relapse`, which burns the streak and leaves a relapse mark in history.
- Streak = number of days (points system comes later — not now).
- Per-habit leaderboard.
- Per-habit rank names (e.g. "Noob" at 5 days), max 10 per habit, settable only by the habit's creator.
- Moderators can set a user's (or their own) streak via a start date or a day count.
- Data isolated per Discord server (guild).
- Fully containerized; Makefile drives run/stop/restart/update.
- App settings in `config.yaml`; Discord token in `.env`.

## Non-goals (for now)

- Points system (planned later — keep streak logic isolated so points can be layered on).
- Per-user timezones. Day boundary is midnight **UTC** for everyone.
- Cross-server/global leaderboards.
- Web dashboard, reminders/DM nudges.
- Grace periods for missed days.
- Importing data from any previous bot — there is none; everyone starts fresh (mods can use `/streak set` to restore counts).

## Anti-goals

- Streak counts that drift or double-count (e.g. if the bot was offline at midnight).
- Unexplained leaderboard changes — every moderator adjustment is visible in history.
- Data leaking between servers.

## Constraints

- Go (module `goonwatch-reborn`, Go 1.27).
- Docker Compose; everything runs in containers. Make targets wrap compose.
- Small community: performance is not a concern; simplicity and correctness are.

## Approaches considered

| Decision | Chosen | Rejected and why |
|---|---|---|
| Storage | **SQLite** file on a Docker volume | Postgres: a second container and ops overhead with no benefit at this scale. |
| SQLite driver | **modernc.org/sqlite** (pure Go, `CGO_ENABLED=0`) | mattn/go-sqlite3: needs cgo, bigger/more complex image, negligible gain. |
| Discord library | **bwmarrin/discordgo** | disgo / arikawa: nicer APIs, smaller ecosystems. |
| Auto-mode counting | **Derive streak on read** from a stored start date | Nightly increment job: drifts or double-counts if bot is down at midnight. |
| Mode | **Per person** (user decision) | Per habit. |
| Missed manual day | **Streak breaks** (user decision) | Grace period; running total. |

Mode choice, missed-day rule, UTC, per-server data, and Make-driven Docker were decided by the user. The rest are builder calls, stated above.

## Domain model

All dates are UTC calendar dates (`YYYY-MM-DD`). "Today" comes from an injectable clock so streak logic is testable.

### Tables

- **habits**: `id`, `guild_id`, `name`, `name_key` (lowercased, unique per guild), `description`, `creator_id`, `created_at`.
- **ranks**: `habit_id`, `days` (int ≥ 1), `name`. Unique `(habit_id, days)`. Max `ranks.max_per_habit` (config, default 10) rows per habit.
- **trackings** (a user adopting a habit): `id`, `habit_id`, `user_id`, `mode` (`manual`|`auto`), `streak_start` (date, nullable), `last_log_date` (date, nullable; manual only), `best_streak` (int), `adopted_at`, `active` (bool). Unique `(habit_id, user_id)`.
- **events** (history): `id`, `tracking_id`, `type` (`adopt`, `leave`, `log`, `relapse`, `missed`, `adjust`, `mode_change`, `transfer`), `date`, `note`, `actor_id` (who caused it; differs from the user for moderator adjusts), `created_at`, `before` / `after` (JSON snapshots of `streak_start`, `last_log_date`, `best_streak`; set on `adjust` so corrections are auditable).

Guild isolation: every habit carries `guild_id`; every query is scoped by it. Ranks/trackings/events hang off habits.

### Streak rules

Streak is counted as **completed days**, with today pending.

**Auto mode**
- `current = today − streak_start` (days). Adopting today → 0 today, 1 tomorrow.
- `/relapse`: record `relapse` event, update `best_streak`, set `streak_start = today` (so new streak is 0 today, 1 tomorrow).

**Manual mode**
- Streak alive if `last_log_date ∈ {today, yesterday}`; then `current = last_log_date − streak_start + 1`. Otherwise `current = 0` (broken).
- `/log`: refused if already logged today. If `last_log_date == yesterday` → extend (`last_log_date = today`). Otherwise → if there was a previous streak, record a `missed` event (dated the first missed day) and update `best_streak`; start fresh `streak_start = last_log_date = today` (streak 1).
- `/relapse`: record `relapse` event, update `best_streak`, clear `streak_start`/`last_log_date`. A `/log` on the same day as a relapse is refused ("new streak starts tomorrow").

**Best streak**: `best_streak = max(best_streak, current)` whenever a streak ends or is adjusted, and the displayed best is always `max(stored best, current)`.

**Mode switch** (`/habit mode`) keeps the current streak:
- manual → auto: if alive with current N, `streak_start = today − N` (auto shows the same N today); if broken, `streak_start = today`.
- auto → manual: if a `log` event already exists for this tracking dated today (i.e. they logged in manual earlier today, switched to auto, and are switching back), `last_log_date = today` and `streak_start = today − (current − 1)`, so no extra log is possible. Otherwise `last_log_date = yesterday`, `streak_start = yesterday − (current − 1)` when current ≥ 1 (user must log today to continue); if current = 0, clear both. *(Builder's call — closes a switch-back-and-forth exploit that would gain a day per round trip.)*
- Records a `mode_change` event.

**Moderator adjust** (`/streak set`), with either `days:N` or `start:YYYY-MM-DD` (exactly one):
- Means "N completed days as of yesterday, today pending."
- Auto: `streak_start = today − N` (or the given date).
- Manual: `last_log_date = yesterday`, `streak_start = yesterday − N + 1` (or the given date); N = 0 clears both.
- Start date must not be in the future. Records an `adjust` event with `actor_id` = moderator and a note like "set to N days".
- Optional `best:N` sets `best_streak` explicitly (can lower it, to correct a mistaken adjust). Without it, `best_streak = max(best_streak, new current)`.
- The `adjust` event stores before/after snapshots so any correction is traceable in `/history`.
- Target must actively track the habit.

**Rank**: highest rank whose `days ≤ current streak`; none if below the lowest.

## Commands (slash commands)

Habit arguments use autocomplete over the server's habits.

| Command | Who | Behaviour |
|---|---|---|
| `/habit create name description` | anyone | Creates habit; creator is owner. Then prompts/offers adopt (creator still picks mode via `/habit adopt`). |
| `/habit adopt habit mode` | anyone | Start tracking. Records `adopt`. |
| `/habit leave habit` | tracker | Stop tracking: tracking marked inactive (hidden from leaderboard), history kept. Re-adopting reactivates it with a fresh streak (`streak_start` cleared/reset, mode chosen anew); old history and best streak stay. *(Builder's call — leaving must not erase relapse marks or mod adjustments.)* |
| `/habit mode habit mode` | tracker | Switch mode (rules above). |
| `/habit edit habit [name] [description]` | creator or mod | Rename/redescribe. |
| `/habit transfer habit user` | mod | Hand ownership (incl. rank control) to another member, e.g. if the creator left the server. *(Builder's call — otherwise an orphaned habit's ranks could never change; ranks stay creator-only otherwise.)* |
| `/habit delete habit` | creator or mod | Deletes habit, ranks, trackings, events. Requires a confirm button. |
| `/habit info habit` | anyone | Description, creator, ranks, tracker count. |
| `/habits` | anyone | List server habits with tracker counts. |
| `/log habit [note]` | manual trackers | Daily log. |
| `/relapse habit [note]` | any tracker | Burn streak, relapse mark. |
| `/rank set habit days name` | creator only | Add or rename rank at threshold (max 10). |
| `/rank remove habit days` | creator only | Remove rank. |
| `/streak [user]` | anyone | A user's habits: mode, current streak, rank, best. |
| `/streak set user habit (days \| start) [best]` | mod | Adjust (rules above). Mods may target themselves. |
| `/leaderboard habit` | anyone | Sorted by current streak desc, tie-break best desc; shows rank, mode, best. Top `leaderboard.size` rows. |
| `/history habit [user]` | anyone | Recent events (newest first, `history.size` rows): logs + notes, relapses (marked), missed days, adjustments (with mod), mode changes. |

Responses are embeds. Everything is public (non-ephemeral) except error messages, which are ephemeral.

**Moderator** = member with Discord *Manage Server* permission, or any role whose ID is in `moderators.role_ids`.

Commands are registered per guild on `GUILD_CREATE` (instant updates; fine for a small community).

## Configuration

`.env` (not committed; `.env.example` is):
```
DISCORD_TOKEN=...
```

`config.yaml` (mounted read-only into the container):
```yaml
database:
  path: /data/goonwatch.db
moderators:
  role_ids: []          # extra moderator roles; Manage Server always counts
ranks:
  max_per_habit: 10
leaderboard:
  size: 15
history:
  size: 15
log:
  level: info
```
Timezone is fixed at UTC, not configurable. The app validates config on startup and fails fast with a clear message.

## Project layout

```
cmd/goonwatch/main.go       # wiring: config, db, bot, signal handling
internal/config/            # load + validate config.yaml and env
internal/store/             # SQLite access, embedded SQL migrations
internal/tracker/           # pure streak/rank/mode logic + service layer (clock injected)
internal/bot/               # discordgo session, command definitions, handlers, embeds
Dockerfile                  # multi-stage, CGO_ENABLED=0, small runtime image, non-root
docker-compose.yml          # bot service, ./data volume, config.yaml mount, env_file .env
Makefile
config.yaml / .env.example
```

## Docker & Make

- Multi-stage Dockerfile: build static binary, run in a minimal image as a non-root user. Container restarts `unless-stopped`.
- Data persisted in a bind-mounted `./data` directory (holds the SQLite file).
- Make targets:
  - `make up` — build if needed and start detached.
  - `make down` — stop and remove containers (data kept).
  - `make restart` — restart the bot container.
  - `make update` — `git pull` (if in a git repo), rebuild image, recreate container.
  - `make logs` — follow logs.
  - `make status` — `docker compose ps`.
  - `make build` — build image only.
  - `make test` — run Go tests (in a Go container, so no local toolchain is required).
  - `make backup` — copy the SQLite DB to `./backups/` with a timestamp.

## Testing

- Unit tests for all streak rules in `internal/tracker` with a fake clock (day rollovers, missed days, relapse, mode switches, adjusts, rank resolution, best streak).
- Store tests against an in-memory/temp SQLite DB, including guild isolation and rank limit.
- Bot handlers kept thin; manually smoke-tested against a real Discord server.

## Left to the builder

- Exact embed styling and wording.
- Migration mechanism details (embedded SQL files applied in order with a version table is fine).
- Error message wording; autocomplete result limits.

## Implementation notes (deviations)

- `/streak [user]` is `/streak view [user]`: Discord doesn't allow a command to have both its own options and subcommands.
- Use cases live in `internal/service`; `internal/tracker` holds only the pure streak rules (avoids an import cycle with `internal/store`).
- Habit transfers are logged to the bot log rather than `events` (events belong to a tracking, and a transfer doesn't).
- `make update` doesn't prune old Docker images; run `docker image prune` yourself occasionally.
