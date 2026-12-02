package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// KeyedRow is a row ID with object keys to delete before the row is purged.
type KeyedRow struct {
	ID   string
	Keys []string
}

func scanKeyedRows(rows pgx.Rows, err error, what string) ([]KeyedRow, error) {
	if err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	return collect(rows, func(r pgx.Rows) (KeyedRow, error) {
		var k KeyedRow
		var key *string
		err := r.Scan(&k.ID, &key)
		if key != nil && *key != "" {
			k.Keys = []string{*key}
		}
		return k, err
	})
}

// ExpiredVisitors returns visitor logs created before cutoff, oldest first.
func ExpiredVisitors(ctx context.Context, db DBTX, cutoff time.Time, limit int) ([]KeyedRow, error) {
	rows, err := db.Query(ctx, `
		SELECT id, photo_object_key FROM visitor_logs
		WHERE created_at < $1 ORDER BY created_at LIMIT $2`, cutoff, limit)
	return scanKeyedRows(rows, err, "ExpiredVisitors")
}

// DeleteVisitor removes a visitor log.
func DeleteVisitor(ctx context.Context, db DBTX, id string) error {
	if _, err := db.Exec(ctx, `DELETE FROM visitor_logs WHERE id = $1`, id); err != nil {
		return fmt.Errorf("DeleteVisitor: %w", err)
	}
	return nil
}

// ExpiredSelfies returns attendance records created before cutoff that still
// reference a selfie.
func ExpiredSelfies(ctx context.Context, db DBTX, cutoff time.Time, limit int) ([]KeyedRow, error) {
	rows, err := db.Query(ctx, `
		SELECT id, selfie_object_key FROM attendance_records
		WHERE selfie_object_key IS NOT NULL AND created_at < $1 ORDER BY created_at LIMIT $2`, cutoff, limit)
	return scanKeyedRows(rows, err, "ExpiredSelfies")
}

// ClearSelfie removes the selfie reference of an attendance record.
func ClearSelfie(ctx context.Context, db DBTX, id string) error {
	return inTx(ctx, db, func(db DBTX) error {
		if _, err := db.Exec(ctx, `UPDATE attendance_records SET selfie_object_key = NULL WHERE id = $1`, id); err != nil {
			return fmt.Errorf("ClearSelfie: %w", err)
		}
		return chainAppend(ctx, db, chainAttendance, id)
	})
}

// ClearAttendanceGPS nulls the clock-in/out positions of up to limit records
// created before cutoff; it returns how many were cleared. The records are
// picked and chained site by site (see clearChained).
func ClearAttendanceGPS(ctx context.Context, db DBTX, cutoff time.Time, limit int) (int64, error) {
	return clearChained(ctx, db, "ClearAttendanceGPS", chainAttendance, `
		WITH picked AS (
		    SELECT id, site_id FROM attendance_records
		    WHERE created_at < $1 AND (gps_lat IS NOT NULL OR clock_out_gps_lat IS NOT NULL
		                               OR gps_lng IS NOT NULL OR clock_out_gps_lng IS NOT NULL)
		    ORDER BY site_id, id LIMIT $2),
		upd AS (
		    UPDATE attendance_records a
		    SET gps_lat = NULL, gps_lng = NULL, clock_out_gps_lat = NULL, clock_out_gps_lng = NULL
		    FROM picked WHERE a.id = picked.id
		      AND (a.gps_lat IS NOT NULL OR a.clock_out_gps_lat IS NOT NULL OR a.gps_lng IS NOT NULL OR a.clock_out_gps_lng IS NOT NULL)
		    RETURNING a.id)
		SELECT picked.id FROM picked JOIN upd ON upd.id = picked.id ORDER BY picked.site_id, picked.id`, cutoff, limit)
}

// clearChained runs a retention UPDATE and chains every changed record in the
// same transaction. The SQL returns the changed ids ordered by site: chain_append
// holds a site's head lock until the transaction commits, so the records of one
// site are appended together and the sites are locked one after the other in the
// same order, and callers keep the batch small (jobs.retentionChainBatch) so a
// lock is not held for long. Entries of one batch share a transaction, so their
// created_at (clock_timestamp at the call, before the head lock is taken) is not
// monotonic in seq across concurrent writers; the entry hash binds it and the
// verifier orders by seq (D-073).
func clearChained(ctx context.Context, db DBTX, op, kind, sql string, args ...any) (int64, error) {
	var n int64
	err := inTx(ctx, db, func(db DBTX) error {
		rows, err := db.Query(ctx, sql, args...)
		if err != nil {
			return fmt.Errorf("%s: %w", op, err)
		}
		ids, err := collect(rows, func(r pgx.Rows) (string, error) {
			var id string
			return id, r.Scan(&id)
		})
		if err != nil {
			return fmt.Errorf("%s: %w", op, err)
		}
		for _, id := range ids {
			if err := chainAppend(ctx, db, kind, id); err != nil {
				return err
			}
		}
		n = int64(len(ids))
		return nil
	})
	return n, err
}

// ClearScanGPS nulls the positions of up to limit checkpoint scans made
// before cutoff, site by site.
func ClearScanGPS(ctx context.Context, db DBTX, cutoff time.Time, limit int) (int64, error) {
	return clearChained(ctx, db, "ClearScanGPS", chainScan, `
		WITH picked AS (
		    SELECT s.id, r.site_id FROM checkpoint_scans s JOIN routes r ON r.id = s.route_id
		    WHERE s.scanned_at < $1 AND (s.gps_lat IS NOT NULL OR s.gps_lng IS NOT NULL)
		    ORDER BY r.site_id, s.id LIMIT $2),
		upd AS (
		    UPDATE checkpoint_scans s SET gps_lat = NULL, gps_lng = NULL
		    FROM picked WHERE s.id = picked.id AND (s.gps_lat IS NOT NULL OR s.gps_lng IS NOT NULL)
		    RETURNING s.id)
		SELECT picked.id FROM picked JOIN upd ON upd.id = picked.id ORDER BY picked.site_id, picked.id`, cutoff, limit)
}

// PurgedRecipient replaces recipients of expired deliveries.
const PurgedRecipient = "[purged]"

// PurgeNotificationLog clears subject, body, recipient and dedupe key of up
// to limit finished deliveries created before cutoff (the row itself stays
// for statistics).
func PurgeNotificationLog(ctx context.Context, db DBTX, cutoff time.Time, limit int) (int64, error) {
	tag, err := db.Exec(ctx, `
		UPDATE notification_log
		SET subject = event_type, body = '', recipient = $3, dedupe_key = NULL, last_error = NULL
		WHERE id IN (SELECT id FROM notification_log
		             WHERE created_at < $1 AND recipient <> $3 AND status <> 'queued' LIMIT $2)`,
		cutoff, limit, PurgedRecipient)
	if err != nil {
		return 0, fmt.Errorf("PurgeNotificationLog: %w", err)
	}
	return tag.RowsAffected(), nil
}

// ExpiredIncidentPhotos returns incidents that occurred before cutoff and
// still reference photos.
func ExpiredIncidentPhotos(ctx context.Context, db DBTX, cutoff time.Time, limit int) ([]KeyedRow, error) {
	rows, err := db.Query(ctx, `
		SELECT id, photo_object_keys FROM incidents
		WHERE occurred_at < $1 AND photo_object_keys <> '[]'::jsonb ORDER BY occurred_at LIMIT $2`, cutoff, limit)
	if err != nil {
		return nil, fmt.Errorf("ExpiredIncidentPhotos: %w", err)
	}
	return collect(rows, func(r pgx.Rows) (KeyedRow, error) {
		var k KeyedRow
		err := r.Scan(&k.ID, &k.Keys)
		return k, err
	})
}

// ClearIncidentPhotos removes the photo references of an incident
// (retention of evidence photos, only when configured).
func ClearIncidentPhotos(ctx context.Context, db DBTX, id string) error {
	return inTx(ctx, db, func(db DBTX) error {
		if _, err := db.Exec(ctx, `UPDATE incidents SET photo_object_keys = '[]'::jsonb WHERE id = $1`, id); err != nil {
			return fmt.Errorf("ClearIncidentPhotos: %w", err)
		}
		return chainAppend(ctx, db, chainIncident, id)
	})
}

// ExpiredDefectPhotos returns defect reports created before cutoff with a photo.
func ExpiredDefectPhotos(ctx context.Context, db DBTX, cutoff time.Time, limit int) ([]KeyedRow, error) {
	rows, err := db.Query(ctx, `
		SELECT id, photo_object_key FROM defect_reports
		WHERE photo_object_key IS NOT NULL AND created_at < $1 ORDER BY created_at LIMIT $2`, cutoff, limit)
	return scanKeyedRows(rows, err, "ExpiredDefectPhotos")
}

// ClearDefectPhoto removes the photo reference of a defect report.
func ClearDefectPhoto(ctx context.Context, db DBTX, id string) error {
	if _, err := db.Exec(ctx, `UPDATE defect_reports SET photo_object_key = NULL WHERE id = $1`, id); err != nil {
		return fmt.Errorf("ClearDefectPhoto: %w", err)
	}
	return nil
}

// ExpiredScanPhotos returns checkpoint scans made before cutoff with a photo.
func ExpiredScanPhotos(ctx context.Context, db DBTX, cutoff time.Time, limit int) ([]KeyedRow, error) {
	rows, err := db.Query(ctx, `
		SELECT id, photo_object_key FROM checkpoint_scans
		WHERE photo_object_key IS NOT NULL AND scanned_at < $1 ORDER BY scanned_at LIMIT $2`, cutoff, limit)
	return scanKeyedRows(rows, err, "ExpiredScanPhotos")
}

// ClearScanPhoto removes the photo reference of a checkpoint scan.
func ClearScanPhoto(ctx context.Context, db DBTX, id string) error {
	return inTx(ctx, db, func(db DBTX) error {
		if _, err := db.Exec(ctx, `UPDATE checkpoint_scans SET photo_object_key = NULL WHERE id = $1`, id); err != nil {
			return fmt.Errorf("ClearScanPhoto: %w", err)
		}
		return chainAppend(ctx, db, chainScan, id)
	})
}

// PlainVisitorIDNumbers returns visitor logs whose ID number is not yet
// encrypted (rows from before BE-S9).
func PlainVisitorIDNumbers(ctx context.Context, db DBTX, encPrefix string, limit int) ([][2]string, error) {
	rows, err := db.Query(ctx, `
		SELECT id, id_number FROM visitor_logs
		WHERE id_number IS NOT NULL AND id_number <> '' AND left(id_number, length($1)) <> $1
		LIMIT $2`, encPrefix, limit)
	if err != nil {
		return nil, fmt.Errorf("PlainVisitorIDNumbers: %w", err)
	}
	return collect(rows, func(r pgx.Rows) ([2]string, error) {
		var v [2]string
		err := r.Scan(&v[0], &v[1])
		return v, err
	})
}

// SetVisitorIDNumber replaces a plaintext ID number with its encrypted form
// (only if it is still the given plaintext).
func SetVisitorIDNumber(ctx context.Context, db DBTX, id, plain, enc string) error {
	if _, err := db.Exec(ctx, `UPDATE visitor_logs SET id_number = $3 WHERE id = $1 AND id_number = $2`, id, plain, enc); err != nil {
		return fmt.Errorf("SetVisitorIDNumber: %w", err)
	}
	return nil
}
