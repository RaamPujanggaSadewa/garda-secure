package service

import (
	"regexp"
	"strings"
	"time"
)

// Media kinds accepted by POST /media; they become part of the object key.
var MediaKinds = []string{"selfie", "checkpoint", "incident", "defect", "visitor"}

// MaxIncidentPhotos is the PRD limit on photos per incident (FR-INC-01).
const MaxIncidentPhotos = 5

var objectKeyRe = regexp.MustCompile(`^sites/[0-9a-f-]{36}/(selfie|checkpoint|incident|defect|visitor)/[0-9a-f-]{36}\.(jpg|png|webp)$`)

// ObjectKey builds the storage key of an uploaded photo (D-012).
func ObjectKey(siteID, kind, id, ext string) string {
	return "sites/" + siteID + "/" + kind + "/" + strings.ToLower(id) + "." + ext
}

// CheckObjectKey verifies an optional photo key belongs to the site. Keys may
// reference photos not uploaded yet (offline capture, FR-OFF-05).
func CheckObjectKey(key *string, siteID string) error {
	if key == nil || *key == "" {
		return nil
	}
	if !objectKeyRe.MatchString(*key) || !strings.HasPrefix(*key, "sites/"+siteID+"/") {
		return BadRequest("invalid_object_key", "photo key %q is not a valid key for this site", *key)
	}
	return nil
}

// readableKeyRe also admits floor plans, which only admins upload (F3).
var readableKeyRe = regexp.MustCompile(`^sites/[0-9a-f-]{36}/(selfie|checkpoint|incident|defect|visitor|floorplan)/[0-9a-f-]{36}\.(jpg|png|webp)$`)

// CheckReadableKey verifies a key passed to GET /media/url belongs to the site.
func CheckReadableKey(key, siteID string) error {
	if !readableKeyRe.MatchString(key) || !strings.HasPrefix(key, "sites/"+siteID+"/") {
		return BadRequest("invalid_object_key", "photo key %q is not a valid key for this site", key)
	}
	return nil
}

// isIncidentKey reports whether key names an incident photo of the site.
// Incidents are readable by client-readonly users, who may not see other kinds.
func isIncidentKey(key, siteID string) bool {
	return objectKeyRe.MatchString(key) && strings.HasPrefix(key, "sites/"+siteID+"/incident/")
}

// CheckIncidentKeys verifies the photo keys of a new incident.
func CheckIncidentKeys(keys []string, siteID string) error {
	for _, k := range keys {
		if k != "" && !isIncidentKey(k, siteID) {
			return BadRequest("invalid_object_key", "photo key %q is not an incident photo of this site", k)
		}
	}
	return nil
}

// IncidentKeys drops the keys an incident may not show. Reads need it too:
// rows stored before CheckIncidentKeys are hash chained and stay as they are.
func IncidentKeys(keys []string, siteID string) []string {
	out := []string{}
	for _, k := range keys {
		if isIncidentKey(k, siteID) {
			out = append(out, k)
		}
	}
	return out
}

// BackupObjectKey names a database dump in the backups bucket.
func BackupObjectKey(t time.Time) string {
	return "postgres/securepatrol-" + t.UTC().Format("20060102-150405") + ".dump"
}
