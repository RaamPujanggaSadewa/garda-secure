//go:build integration

package integration

import (
	"bytes"
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/securepatrol/backend/internal/config"
	"github.com/securepatrol/backend/internal/service"
)

// TAQ-25: an incident may only carry incident photos. Anything else would be
// handed to client-readonly users, who may not see selfies or visitor IDs.
func TestIncidentPhotoKind(t *testing.T) {
	s3 := &fakeS3{objs: map[string]fakeObj{}}
	srv := httptest.NewServer(s3)
	defer srv.Close()
	e := newEnv(t, func(c *config.Config) { c.MinioEndpoint = strings.TrimPrefix(srv.URL, "http://") })
	admin := e.web(realm3, "kind-admin", "admin")
	client := e.web(realm3, "kind-client", "client-readonly")
	f := e.newFieldSite(realm3, admin, "Photo kind")

	keys := map[string]string{}
	for i, kind := range service.MediaKinds {
		id := uuid.NewString()
		e.expect(e.upload(f.tablet, f.guard, kind, id, jpegWithGPS(t, uint8(40*i+10))), 201, "upload "+kind)
		keys[kind] = service.ObjectKey(f.site, kind, id, "jpg")
	}

	// Write: every other kind is refused, also next to a valid incident photo.
	for _, kind := range service.MediaKinds {
		if kind == "incident" {
			continue
		}
		r := e.do("POST", "/api/v1/incidents", f.tablet, f.guard, map[string]any{
			"type": "theft", "photo_object_keys": []string{keys["incident"], keys[kind]},
		})
		if r.status != 400 || r.str("code") != "invalid_object_key" {
			t.Errorf("incident with a %s photo: %d %s, want 400 invalid_object_key", kind, r.status, r.raw)
		}
	}

	// Read: a row stored before the write check (it is hash chained, so it
	// cannot be rewritten) must not hand out the foreign photo.
	var old string
	if err := e.pool.QueryRow(context.Background(), `INSERT INTO incidents
		(site_id, guard_id, type, severity, occurred_at, photo_object_keys)
		VALUES ($1, $2, 'theft', 'low', now(), $3) RETURNING id`,
		f.site, f.guard, []string{keys["selfie"], keys["incident"], keys["visitor"]}).Scan(&old); err != nil {
		t.Fatal(err)
	}
	detail := e.expect(e.do("GET", "/api/v1/incidents/"+old, client, "", nil), 200, "client reads old incident").obj()
	var served []string
	for _, p := range detail["photos"].([]any) {
		served = append(served, p.(map[string]any)["key"].(string))
	}
	if len(served) != 1 || served[0] != keys["incident"] {
		t.Errorf("photos served to client-readonly = %v, want only %s", served, keys["incident"])
	}
	pdf := e.expect(e.do("GET", "/api/v1/incidents/"+old+"/pdf", client, "", nil), 200, "client reads old incident pdf").raw
	if n := bytes.Count(pdf, []byte("/Subtype /Image")); n != 1 {
		t.Errorf("incident pdf embeds %d images, want only the incident photo", n)
	}
}

// TAQ-25: the audit log has no site column, so a site-limited user cannot be
// given a part of it and gets none.
func TestAuditRefusesSiteLimitedUsers(t *testing.T) {
	e := newEnv(t)
	admin := e.web(realm3, "aud-admin", "admin")
	f := e.newFieldSite(realm3, admin, "Audit scope")

	for name, sites := range map[string][]string{"own site": {f.site}, "no valid site": {"garbage"}} {
		r := e.do("GET", "/api/v1/audit", e.webSites(realm3, "aud-limited", sites, "admin"), "", nil)
		if r.status != 403 || r.str("code") != "audit_site_limited" {
			t.Errorf("%s: %d %.120s, want 403 audit_site_limited", name, r.status, r.raw)
		}
	}
	if l := e.expect(e.do("GET", "/api/v1/audit?resource_type=sites", admin, "", nil), 200, "whole-realm admin").obj()["rows"].([]any); len(l) == 0 {
		t.Error("whole-realm admin sees no audit rows")
	}
}
