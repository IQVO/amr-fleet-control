-- area_closures: one row per fleet and traffic area, the last closure of that area (ADR 0008); a row's
-- columns are closure.State. The table is added alone: nothing existing changes, so the image deployed
-- before this migration keeps running on the migrated database.
-- An area without a row has no closure. status OPEN keeps the last closure's fields (the row is the last
-- closure of the area, never deleted). The robots inside an area are computed live and never stored.
-- clearing_since is the start of the current CLEARING period (the request or the last revert); the stall
-- timeout counts from it.
-- stalled is not a column: it is true exactly when stalled_at IS NOT NULL and status = 'CLEARING'.
CREATE TABLE area_closures (
    fleet_id          TEXT        NOT NULL,
    area_id           TEXT        NOT NULL,
    closure_id        TEXT        NOT NULL,
    status            TEXT        NOT NULL CHECK (status IN ('OPEN', 'CLEARING', 'CLOSED')),
    reason            TEXT        NOT NULL,
    map_version       TEXT        NOT NULL,
    handoff_point_ids JSONB       NOT NULL,
    requested_at      TIMESTAMPTZ,
    cleared_at        TIMESTAMPTZ,
    reopened_at       TIMESTAMPTZ,
    stalled_at        TIMESTAMPTZ,
    clearing_since    TIMESTAMPTZ,
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (fleet_id, area_id)
);

-- A closure id names one area of one fleet for good: the use case refuses an id another area holds, and this index
-- makes it a fact of the table as well.
CREATE UNIQUE INDEX idx_area_closures_closure_id ON area_closures (fleet_id, closure_id);
