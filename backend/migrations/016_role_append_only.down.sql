-- rollback: clean
-- loses: nothing (restores garda_apply_role_grants to the 013 wording; sp_runtime regains UPDATE/DELETE on flag_reviews and export_audit)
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

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'sp_runtime') THEN
        GRANT UPDATE, DELETE ON flag_reviews, export_audit TO sp_runtime;
    END IF;
END $$;
