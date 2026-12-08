-- TAQ-30: a guard works at guards.site_id (the home site, which manages them)
-- and at the extra sites listed here.

CREATE TABLE guard_sites (
    guard_id   uuid        NOT NULL REFERENCES guards(id) ON DELETE CASCADE,
    site_id    uuid        NOT NULL REFERENCES sites(id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (guard_id, site_id)
);
CREATE INDEX idx_guard_sites_site ON guard_sites(site_id);
