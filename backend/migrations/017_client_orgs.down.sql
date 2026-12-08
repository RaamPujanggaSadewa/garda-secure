-- Only the grouping of sites under client companies is lost. Read docs/runbook.md
-- section 7 first: client users must be checked and disabled BEFORE rolling back.
ALTER TABLE push_users DROP COLUMN client_org_id, DROP COLUMN all_client_sites;
ALTER TABLE sites DROP COLUMN client_org_id;
DROP TABLE client_orgs;
