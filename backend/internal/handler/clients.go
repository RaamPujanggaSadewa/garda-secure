package handler

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/securepatrol/backend/internal/middleware"
	"github.com/securepatrol/backend/internal/model"
	"github.com/securepatrol/backend/internal/repository"
	"github.com/securepatrol/backend/internal/service"
)

// Client companies (TAQ-25). Only an unrestricted admin of the vendor realm
// chooses which client a site belongs to: a site-limited one could otherwise
// group sites they cannot see.

// vendorAdmin returns the vendor realm when the caller is such an admin. The
// route already requires the role admin.
func (h *Handler) vendorAdmin(c *fiber.Ctx) (string, error) {
	vendor, err := repository.VendorRealm(c.Context(), h.DB, h.Cfg.VendorRealm)
	if err != nil {
		return "", err
	}
	if vendor == "" {
		return "", service.Conflict("clients_disabled", "client companies are not enabled on this installation (VENDOR_REALM)")
	}
	if p := middleware.GetPrincipal(c); p.Realm != vendor || p.SitesRestricted {
		return "", service.Forbidden("vendor_admin_required", "only an admin of the vendor who is not limited to some locations may do this")
	}
	return vendor, nil
}

// namedClient loads the client a request names.
func namedClient(c *fiber.Ctx, db repository.DBTX, id string) (*model.ClientOrg, error) {
	u, err := uuid.Parse(id)
	if err != nil {
		return nil, service.BadRequest("unknown_client", "unknown client company")
	}
	client, err := repository.GetClient(c.Context(), db, u.String())
	if errors.Is(err, repository.ErrNotFound) {
		return nil, service.BadRequest("unknown_client", "unknown client company")
	}
	return client, err
}

// clientRealm is where a client's sites live: its own realm, or the vendor's.
func clientRealm(client *model.ClientOrg, vendor string) string {
	if client.HomeRealm != nil {
		return *client.HomeRealm
	}
	return vendor
}

// clientForNewSite is the realm and client of a new site: the caller's realm
// and the client whose own realm that is, unless an unrestricted vendor admin
// names one, whose realm the site then gets (I1).
func (h *Handler) clientForNewSite(c *fiber.Ctx, callerRealm string, named *string) (string, *string, error) {
	derived, err := repository.HomeClientID(c.Context(), h.DB, callerRealm)
	if err != nil {
		return "", nil, err
	}
	if named == nil || *named == "" || (derived != nil && strings.EqualFold(*derived, *named)) {
		return callerRealm, derived, nil
	}
	vendor, err := h.vendorAdmin(c)
	if err != nil {
		return "", nil, err
	}
	client, err := namedClient(c, h.DB, *named)
	if err != nil {
		return "", nil, err
	}
	// An inactive client may have left KEYCLOAK_REALMS; that refusal comes first.
	if client.HomeRealm != nil && client.Active {
		if err := h.homeRealm(*client.HomeRealm, vendor); err != nil {
			return "", nil, err
		}
	}
	return clientRealm(client, vendor), &client.ID, nil
}

// setSiteClient groups a site under a client. A client once set cannot be
// changed or cleared while anything references the site (owner choice D).
func (h *Handler) setSiteClient(c *fiber.Ctx) error {
	vendor, err := h.vendorAdmin(c)
	if err != nil {
		return h.fail(c, err)
	}
	site, err := h.siteFor(c, c.Params("id"))
	if err != nil {
		return h.fail(c, err)
	}
	var b map[string]*string
	if err := parse(c, &b); err != nil {
		return h.fail(c, err)
	}
	named, ok := b["client_org_id"]
	if !ok { // an empty body must not clear the client
		return h.fail(c, service.BadRequest("client_org_id_required", "client_org_id is required (null clears it)"))
	}
	middleware.SetAuditBefore(c, site)
	ctx := c.Context()
	out := site
	err = pgx.BeginFunc(ctx, h.DB, func(tx pgx.Tx) error {
		cur, err := repository.LockSite(ctx, tx, site.ID)
		if err != nil {
			return err
		}
		var next *string
		if named != nil && *named != "" {
			client, err := namedClient(c, tx, *named)
			if err != nil {
				return err
			}
			// A site's realm never changes.
			if clientRealm(client, vendor) != *cur.KeycloakRealm {
				return service.Conflict("client_realm_mismatch", "this client's locations belong to another organisation (realm)")
			}
			next = &client.ID
		}
		if next != nil && (cur.ClientOrgID == nil || *next != *cur.ClientOrgID) {
			active, err := repository.LockClient(ctx, tx, *next, false)
			if err != nil {
				return err
			}
			if !active {
				return errClientInactive
			}
		}
		if cur.ClientOrgID != nil && (next == nil || *next != *cur.ClientOrgID) {
			used, err := repository.SiteHasRecords(ctx, tx, cur.ID)
			if err != nil {
				return err
			}
			if used {
				return service.Conflict("site_client_locked", "this location already has records, so its client company cannot change")
			}
		}
		out, err = repository.SetSiteClient(ctx, tx, cur.ID, next)
		return err
	})
	if err != nil {
		return h.fail(c, err)
	}
	return c.JSON(out)
}

func (h *Handler) listClients(c *fiber.Ctx) error {
	if _, err := h.vendorAdmin(c); err != nil {
		return h.fail(c, err)
	}
	clients, err := repository.ListClients(c.Context(), h.DB)
	if err != nil {
		return h.fail(c, err)
	}
	return c.JSON(clients)
}

// homeRealm validates a realm that is to become a client's own.
func (h *Handler) homeRealm(realm, vendor string) error {
	if !slices.Contains(h.Cfg.KeycloakRealms, realm) {
		return service.BadRequest("client_realm_unknown", "this realm is not configured on the server (KEYCLOAK_REALMS)").WithField("home_realm")
	}
	if realm == vendor {
		return service.BadRequest("client_realm_vendor", "the vendor realm cannot be a client's own realm").WithField("home_realm")
	}
	return nil
}

// previewClientRealm shows what creating a client with this home realm would
// group, so a realm holding two customers is noticed first.
func (h *Handler) previewClientRealm(c *fiber.Ctx) error {
	vendor, err := h.vendorAdmin(c)
	if err != nil {
		return h.fail(c, err)
	}
	realm := c.Query("home_realm")
	if err := h.homeRealm(realm, vendor); err != nil {
		return h.fail(c, err)
	}
	g, err := freeRealm(c.Context(), h.DB, realm)
	if err != nil {
		return h.fail(c, err)
	}
	return c.JSON(g)
}

// freeRealm is what a client taking this realm as its own would group; a 409
// when the realm already belongs to one.
func freeRealm(ctx context.Context, db repository.DBTX, realm string) (*repository.RealmGrouping, error) {
	taken, err := repository.HomeClientID(ctx, db, realm)
	if err != nil {
		return nil, err
	}
	if taken != nil {
		return nil, service.Conflict("client_realm_taken", "another client company already has this realm").WithField("home_realm")
	}
	g, err := repository.GetRealmGrouping(ctx, db, realm)
	if err != nil {
		return nil, err
	}
	if g.Assigned {
		return nil, service.Conflict("client_realm_in_use", "this realm holds locations of another client company").WithField("home_realm")
	}
	return g, nil
}

type clientBody struct {
	Name      string  `json:"name"`
	HomeRealm *string `json:"home_realm"`
}

func (h *Handler) clientName(c *fiber.Ctx, name *string, exceptID string) error {
	*name = strings.TrimSpace(*name)
	if *name == "" {
		return service.BadRequest("name_required", "name is required")
	}
	if err := service.CheckLengths(service.S("name", *name, service.MaxName)); err != nil {
		return err
	}
	taken, err := repository.ClientNameTaken(c.Context(), h.DB, *name, exceptID)
	if err != nil {
		return err
	}
	if taken {
		return service.Conflict("client_name_taken", "a client company with this name already exists").WithField("name")
	}
	return nil
}

// createClient adds a client company. With a home realm, that realm's ungrouped
// sites become the client's in the same transaction.
func (h *Handler) createClient(c *fiber.Ctx) error {
	vendor, err := h.vendorAdmin(c)
	if err != nil {
		return h.fail(c, err)
	}
	var b clientBody
	if err := parse(c, &b); err != nil {
		return h.fail(c, err)
	}
	if err := h.clientName(c, &b.Name, ""); err != nil {
		return h.fail(c, err)
	}
	b.HomeRealm = nilIfEmpty(b.HomeRealm)
	if b.HomeRealm != nil {
		if err := h.homeRealm(*b.HomeRealm, vendor); err != nil {
			return h.fail(c, err)
		}
	}
	ctx := c.Context()
	id := uuid.NewString()
	err = pgx.BeginFunc(ctx, h.DB, func(tx pgx.Tx) error {
		if b.HomeRealm == nil {
			return repository.CreateClient(ctx, tx, id, b.Name, nil)
		}
		if _, err := freeRealm(ctx, tx, *b.HomeRealm); err != nil {
			return err
		}
		if err := repository.CreateClient(ctx, tx, id, b.Name, b.HomeRealm); err != nil {
			return err
		}
		return repository.AssignRealmSites(ctx, tx, id, *b.HomeRealm)
	})
	if err != nil {
		return h.fail(c, err)
	}
	client, err := repository.GetClient(ctx, h.DB, id)
	if err != nil {
		return h.fail(c, err)
	}
	return c.Status(fiber.StatusCreated).JSON(client)
}

func (h *Handler) renameClient(c *fiber.Ctx) error {
	if _, err := h.vendorAdmin(c); err != nil {
		return h.fail(c, err)
	}
	ctx := c.Context()
	client, err := repository.GetClient(ctx, h.DB, c.Params("id"))
	if err != nil {
		return h.fail(c, err)
	}
	middleware.SetAuditBefore(c, client)
	var b clientBody
	if err := parse(c, &b); err != nil {
		return h.fail(c, err)
	}
	if err := h.clientName(c, &b.Name, client.ID); err != nil {
		return h.fail(c, err)
	}
	if err := repository.RenameClient(ctx, h.DB, client.ID, b.Name); err != nil {
		return h.fail(c, err)
	}
	client.Name = b.Name
	return c.JSON(client)
}

// errClientInactive refuses to open anything at a site of an inactive client.
var errClientInactive = service.Conflict("client_inactive", "this location belongs to a deactivated client company")

// siteClientOpen refuses a write that would add work to a site of an inactive
// client. Deactivating and revoking stay possible and do not call it.
func siteClientOpen(ctx context.Context, tx pgx.Tx, siteID string) error {
	inactive, err := repository.SiteClientInactive(ctx, tx, siteID)
	if err != nil {
		return err
	}
	if inactive {
		return errClientInactive
	}
	return nil
}

// withOpenClient runs fn while the client (nil = none) is active and cannot be
// deactivated.
func (h *Handler) withOpenClient(c *fiber.Ctx, clientID *string, fn func(tx pgx.Tx) error) error {
	return pgx.BeginFunc(c.Context(), h.DB, func(tx pgx.Tx) error {
		if clientID != nil {
			active, err := repository.LockClient(c.Context(), tx, *clientID, false)
			if err != nil {
				return err
			}
			if !active {
				return errClientInactive
			}
		}
		return fn(tx)
	})
}

// deactivateClient needs every site of the client deactivated first, and no
// tablet or future shift left on them.
func (h *Handler) deactivateClient(c *fiber.Ctx) error { return h.setClientActive(c, false) }

func (h *Handler) activateClient(c *fiber.Ctx) error { return h.setClientActive(c, true) }

func (h *Handler) setClientActive(c *fiber.Ctx, active bool) error {
	vendor, err := h.vendorAdmin(c)
	if err != nil {
		return h.fail(c, err)
	}
	ctx := c.Context()
	client, err := repository.GetClient(ctx, h.DB, c.Params("id"))
	if err != nil {
		return h.fail(c, err)
	}
	if active && client.HomeRealm != nil {
		if err := h.homeRealm(*client.HomeRealm, vendor); err != nil {
			return h.fail(c, err)
		}
	}
	middleware.SetAuditBefore(c, client)
	err = pgx.BeginFunc(ctx, h.DB, func(tx pgx.Tx) error {
		if _, err := repository.LockClient(ctx, tx, client.ID, true); err != nil {
			return err
		}
		if !active {
			n, err := repository.CountActiveClientSites(ctx, tx, client.ID)
			if err != nil {
				return err
			}
			if n > 0 {
				return service.Conflict("client_has_active_sites", "%d location(s) of this client are still active", n)
			}
			devices, shifts, err := repository.CountClientWork(ctx, tx, client.ID)
			if err != nil {
				return err
			}
			if devices > 0 {
				return service.Conflict("client_has_active_devices", "%d active tablet(s) are still assigned to this client's locations", devices)
			}
			if shifts > 0 {
				return service.Conflict("client_has_future_shifts", "%d upcoming shift(s) exist at this client's locations", shifts)
			}
		}
		return repository.SetClientActive(ctx, tx, client.ID, active)
	})
	if err != nil {
		return h.fail(c, err)
	}
	client.Active = active
	return c.JSON(client)
}
