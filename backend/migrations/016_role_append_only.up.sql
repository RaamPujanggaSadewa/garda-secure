-- 016 TAQ-57: the runtime role no longer holds UPDATE, DELETE or TRUNCATE on the
-- append-only tables flag_reviews and export_audit. Their triggers stay (they bind the
-- owner role, which privileges cannot). The app only inserts and reads them
-- (ReviewFlag: INSERT ... ON CONFLICT DO NOTHING; export_audit: INSERT and SELECT), and
-- chain_append is untouched. Redefines the idempotent grant function of 013 (also run
-- by infra/scripts/db-roles.sh) and applies it. Tables added later keep the default
-- grants. ASCII only.

CREATE OR REPLACE FUNCTION garda_apply_role_grants() RETURNS void
    LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'sp_runtime') THEN
        GRANT USAGE ON SCHEMA public TO sp_runtime;
        GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO sp_runtime;
        GRANT USAGE, SELECT, UPDATE ON ALL SEQUENCES IN SCHEMA public TO sp_runtime;
        -- The chain and signer tables are written by chain_append / the signer only.
        REVOKE INSERT, UPDATE, DELETE, TRUNCATE ON record_chain, record_chain_heads, signed_heads, keyring FROM sp_runtime;
        REVOKE UPDATE ON SEQUENCE signed_heads_id_seq, keyring_id_seq FROM sp_runtime;
        REVOKE INSERT, UPDATE, DELETE, TRUNCATE ON schema_migrations FROM sp_runtime;
        -- Append-only by trigger and now by privilege too: the app adds and reads rows, never changes them.
        REVOKE UPDATE, DELETE, TRUNCATE ON flag_reviews, export_audit FROM sp_runtime;
        GRANT EXECUTE ON FUNCTION chain_append(TEXT, UUID, TEXT) TO sp_runtime;
        -- Tables and sequences added by later migrations (run as this role).
        EXECUTE format('ALTER DEFAULT PRIVILEGES FOR ROLE %I IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO sp_runtime', current_user);
        EXECUTE format('ALTER DEFAULT PRIVILEGES FOR ROLE %I IN SCHEMA public GRANT USAGE, SELECT, UPDATE ON SEQUENCES TO sp_runtime', current_user);
    END IF;
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'sp_signer') THEN
        GRANT USAGE ON SCHEMA public TO sp_signer;
        GRANT SELECT ON record_chain, record_chain_heads TO sp_signer;
        GRANT SELECT (id, timezone) ON sites TO sp_signer;       -- day end is the site's
        GRANT SELECT, INSERT ON signed_heads, keyring TO sp_signer;
        GRANT USAGE ON SEQUENCE signed_heads_id_seq, keyring_id_seq TO sp_signer;
        GRANT EXECUTE ON FUNCTION chain_entry_hash(UUID, BIGINT, TEXT, UUID, BYTEA, BYTEA, SMALLINT, TEXT, TIMESTAMPTZ) TO sp_signer;
        GRANT EXECUTE ON FUNCTION chain_links_break(UUID, BIGINT) TO sp_signer;
    END IF;
END $$;
SELECT garda_apply_role_grants();
