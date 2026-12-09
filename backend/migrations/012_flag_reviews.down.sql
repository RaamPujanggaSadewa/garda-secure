-- rollback: lossy
-- loses: flag_reviews (the review marks); the flags themselves stay on the records
DROP TABLE IF EXISTS flag_reviews;
DROP FUNCTION IF EXISTS flag_reviews_immutable();
