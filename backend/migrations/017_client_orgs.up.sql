-- 017 TAQ-25: client companies inside one vendor. Additive only: a site may belong
-- to a client company, and the push snapshot gets the two columns the enforcement
-- needs. No record, chain or signed table is touched. ASCII only.

CREATE TABLE client_orgs (
    id         UUID        PRIMARY KEY,
    name       TEXT        NOT NULL,
    home_realm TEXT        UNIQUE,                  -- NULL = the client lives in the vendor realm
    active     BOOLEAN     NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uq_client_orgs_name ON client_orgs (lower(name));

ALTER TABLE sites ADD COLUMN client_org_id UUID REFERENCES client_orgs(id);
CREATE INDEX idx_sites_client_org ON sites (client_org_id);

ALTER TABLE push_users
    ADD COLUMN client_org_id UUID,
    ADD COLUMN all_client_sites BOOLEAN NOT NULL DEFAULT false;
