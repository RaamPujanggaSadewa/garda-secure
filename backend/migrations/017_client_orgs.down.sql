-- rollback: lossy
-- loses: client_orgs; sites.client_org_id; push_users.client_org_id/all_client_sites (the grouping of sites under client companies)
-- notes: runbook §7 — client users must be checked and disabled BEFORE rolling back
ALTER TABLE push_users DROP COLUMN client_org_id, DROP COLUMN all_client_sites;
ALTER TABLE sites DROP COLUMN client_org_id;
DROP TABLE client_orgs;
