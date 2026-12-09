-- rollback: lossy
-- loses: record_chain, record_chain_heads (per-site hash chain over attendance, scan and incident records); chain_* functions
DROP FUNCTION chain_first_break(UUID);
DROP FUNCTION chain_unchained_records(UUID);
DROP FUNCTION chain_append(TEXT, UUID, TEXT);
DROP FUNCTION chain_entry_hash(UUID, BIGINT, TEXT, UUID, BYTEA, BYTEA, SMALLINT, TEXT, TIMESTAMPTZ);
DROP FUNCTION chain_record_hash(TEXT, UUID);
DROP FUNCTION chain_record_site(TEXT, UUID);
DROP FUNCTION chain_genesis(UUID);
DROP TABLE record_chain;
DROP TABLE record_chain_heads;
DROP FUNCTION record_chain_heads_guard();
DROP FUNCTION record_chain_append_only();
