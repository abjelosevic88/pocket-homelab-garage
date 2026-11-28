-- Vehicle value/specs, tyre sets & swap history, and revocable public service-book share links.

ALTER TABLE vehicles ADD COLUMN estimated_value INTEGER NOT NULL DEFAULT 0;
ALTER TABLE vehicles ADD COLUMN specs TEXT NOT NULL DEFAULT '{}';

CREATE TABLE tyre_sets (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    vehicle_id       INTEGER NOT NULL REFERENCES vehicles(id) ON DELETE CASCADE,
    name             TEXT    NOT NULL DEFAULT '',
    season           TEXT    NOT NULL DEFAULT 'summer', -- summer | winter | all_season | track | other
    brand            TEXT    NOT NULL DEFAULT '',
    model            TEXT    NOT NULL DEFAULT '',
    size             TEXT    NOT NULL DEFAULT '',
    dot              TEXT    NOT NULL DEFAULT '',       -- 4-digit WWYY
    purchase_date    TEXT    NOT NULL DEFAULT '',
    purchase_price   INTEGER NOT NULL DEFAULT 0,
    currency         TEXT    NOT NULL DEFAULT 'EUR',
    tread_mm         REAL    NOT NULL DEFAULT 0,
    storage_location TEXT    NOT NULL DEFAULT '',
    active           INTEGER NOT NULL DEFAULT 0,
    mounted_at       TEXT    NOT NULL DEFAULT '',
    mounted_odo      REAL    NOT NULL DEFAULT 0,
    accumulated_km   REAL    NOT NULL DEFAULT 0,
    notes            TEXT    NOT NULL DEFAULT '',
    created_at       TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    updated_at       TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX idx_tyre_sets_vehicle ON tyre_sets(vehicle_id);

CREATE TABLE tyre_swaps (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    vehicle_id  INTEGER NOT NULL REFERENCES vehicles(id) ON DELETE CASCADE,
    tyre_set_id INTEGER NOT NULL REFERENCES tyre_sets(id) ON DELETE CASCADE,
    date        TEXT    NOT NULL,
    odometer    REAL    NOT NULL DEFAULT 0,
    tread_mm    REAL    NOT NULL DEFAULT 0,
    notes       TEXT    NOT NULL DEFAULT '',
    created_at  TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX idx_tyre_swaps_vehicle ON tyre_swaps(vehicle_id, date DESC);
CREATE INDEX idx_tyre_swaps_set ON tyre_swaps(tyre_set_id);

CREATE TABLE vehicle_shares (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    vehicle_id     INTEGER NOT NULL REFERENCES vehicles(id) ON DELETE CASCADE,
    token          TEXT    NOT NULL UNIQUE,
    label          TEXT    NOT NULL DEFAULT '',
    show_prices    INTEGER NOT NULL DEFAULT 1,
    show_notes     INTEGER NOT NULL DEFAULT 0,
    show_fuel      INTEGER NOT NULL DEFAULT 0,
    show_documents INTEGER NOT NULL DEFAULT 0,
    expires_at     TEXT    NOT NULL DEFAULT '',
    views          INTEGER NOT NULL DEFAULT 0,
    created_by     INTEGER REFERENCES users(id) ON DELETE SET NULL,
    created_at     TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX idx_vehicle_shares_vehicle ON vehicle_shares(vehicle_id);
