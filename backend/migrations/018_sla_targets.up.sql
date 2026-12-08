-- 018 TAQ-28: scorecard targets. One row per client company, or per realm for
-- sites that belong to none (a realm-per-client install). NULL = no target set.
-- Additive only. ASCII only.

CREATE TABLE sla_targets (
    client_org_id           UUID             UNIQUE REFERENCES client_orgs(id),
    keycloak_realm          TEXT             UNIQUE,
    patrol_completion_pct   DOUBLE PRECISION CHECK (patrol_completion_pct BETWEEN 0 AND 100),
    schedule_compliance_pct DOUBLE PRECISION CHECK (schedule_compliance_pct BETWEEN 0 AND 100),
    attendance_pct          DOUBLE PRECISION CHECK (attendance_pct BETWEEN 0 AND 100),
    on_time_pct             DOUBLE PRECISION CHECK (on_time_pct BETWEEN 0 AND 100),
    sos_response_minutes    DOUBLE PRECISION CHECK (sos_response_minutes > 0 AND sos_response_minutes <= 1440),
    updated_by              TEXT             NOT NULL,
    updated_at              TIMESTAMPTZ      NOT NULL DEFAULT now(),
    CHECK (num_nonnulls(client_org_id, keycloak_realm) = 1)
);
