CREATE TABLE habits (
    id          INTEGER PRIMARY KEY,
    guild_id    TEXT    NOT NULL,
    name        TEXT    NOT NULL,
    name_key    TEXT    NOT NULL,
    description TEXT    NOT NULL DEFAULT '',
    creator_id  TEXT    NOT NULL,
    created_at  INTEGER NOT NULL,
    UNIQUE (guild_id, name_key)
);

CREATE TABLE ranks (
    habit_id INTEGER NOT NULL REFERENCES habits(id) ON DELETE CASCADE,
    days     INTEGER NOT NULL CHECK (days >= 1),
    name     TEXT    NOT NULL,
    PRIMARY KEY (habit_id, days)
);

CREATE TABLE trackings (
    id           INTEGER PRIMARY KEY,
    habit_id     INTEGER NOT NULL REFERENCES habits(id) ON DELETE CASCADE,
    user_id      TEXT    NOT NULL,
    mode         TEXT    NOT NULL CHECK (mode IN ('manual', 'auto')),
    streak_start INTEGER,          -- tracker.Day (days since epoch, UTC)
    last_log     INTEGER,          -- tracker.Day, manual mode only
    best_streak  INTEGER NOT NULL DEFAULT 0,
    adopted_at   INTEGER NOT NULL,
    active       INTEGER NOT NULL DEFAULT 1,
    UNIQUE (habit_id, user_id)
);

CREATE TABLE events (
    id          INTEGER PRIMARY KEY,
    tracking_id INTEGER NOT NULL REFERENCES trackings(id) ON DELETE CASCADE,
    type        TEXT    NOT NULL,
    day         INTEGER NOT NULL,  -- tracker.Day the event applies to
    note        TEXT    NOT NULL DEFAULT '',
    actor_id    TEXT    NOT NULL,
    before      TEXT,              -- JSON snapshot (adjust events)
    after       TEXT,
    created_at  INTEGER NOT NULL
);

CREATE INDEX events_tracking ON events (tracking_id, id);
CREATE INDEX trackings_user ON trackings (user_id);
