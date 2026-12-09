-- rollback: clean
-- loses: nothing (drops only the chain_record_canonical function and the idx_record_chain_site_time index)
DROP INDEX IF EXISTS idx_record_chain_site_time;
DROP FUNCTION IF EXISTS chain_record_canonical(TEXT, UUID);
