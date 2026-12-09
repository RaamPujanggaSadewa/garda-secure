-- rollback: lossy
-- loses: guard_sites (cross-site guard placements)
-- notes: shifts and attendance records at the extra sites stay
DROP TABLE IF EXISTS guard_sites;
