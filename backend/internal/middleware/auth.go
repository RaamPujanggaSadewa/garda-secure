package middleware

import (
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/securepatrol/backend/internal/kcadmin"
	"github.com/securepatrol/backend/internal/model"
)

// Realm roles.
const (
	RoleAdmin          = "admin"
	RoleSupervisor     = "supervisor"
	RoleHR             = "hr"
	RoleClientReadonly = "client-readonly"
	RoleDevice         = "device"
	// RolePlatformAdmin is the install-wide operator: notification channel
	// settings and backups. Realm admins without it cannot change them.
	RolePlatformAdmin = "platform-admin"
)

// webRoles are the roles honoured only in tokens of the web client.
var webRoles = []string{RoleAdmin, RoleSupervisor, RoleHR, RoleClientReadonly, RolePlatformAdmin}

// Principal is the authenticated caller, derived from a validated JWT.
type Principal struct {
	Subject  string
	Username string
	Realm    string
	ClientID string
	Roles    []string
	// AuthTime is the "auth_time" claim: when the user last primary-authenticated
	// at Keycloak. Used by fresh-OTP gates on destructive ops (TAQ-37 Part 2).
	// Zero when the token carries no auth_time claim.
	AuthTime time.Time
	// Sites lists the site IDs a web user is limited to (Keycloak user
	// attribute "sites" mapped into the access-token claim "sites", D-035).
	// SitesRestricted is false when the claim is absent or empty: the user
	// sees every site of the realm. A claim whose values are all invalid
	// restricts the user to no site at all (fail closed).
	Sites           []string
	SitesRestricted bool
	// HasClientOrg: the token carries a "client_org" claim (TAQ-25), whatever
	// its value. ClientOrg is the client ID when the claim is exactly one,
	// else "". SitesByClient: "sites" is exactly ["by-client"].
	// SitesExact: "sites" is that, or site IDs only.
	HasClientOrg  bool
	ClientOrg     string
	SitesByClient bool
	SitesExact    bool
}

// SetAccessClaims reads the access claims of the web client's token, or the
// same user attributes from Keycloak. A client_org claim drops every role but
// client-readonly: a client never holds a staff role.
func (p *Principal) SetAccessClaims(sites, clientOrg any, hasClientOrg bool) {
	p.Sites, p.SitesRestricted = extractSites(sites)
	raw := claimList(sites)
	p.SitesByClient = len(raw) == 1 && raw[0] == kcadmin.ByClient
	p.SitesExact = p.SitesByClient || len(raw) > 0 && !slices.ContainsFunc(raw, func(s string) bool {
		_, err := uuid.Parse(s)
		return err != nil
	})
	p.HasClientOrg = hasClientOrg
	if !hasClientOrg {
		return
	}
	if ids := claimList(clientOrg); len(ids) == 1 {
		if u, err := uuid.Parse(ids[0]); err == nil {
			p.ClientOrg = u.String()
		}
	}
	p.Roles = slices.DeleteFunc(p.Roles, func(r string) bool { return r != RoleClientReadonly })
}

// Scope is what the principal may see.
func (p *Principal) Scope() model.Scope {
	return model.Scope{Realm: p.Realm, Limited: p.SitesRestricted, Sites: p.Sites}
}

// HasRole reports whether the principal holds any of the given roles.
func (p *Principal) HasRole(roles ...string) bool {
	for _, r := range roles {
		if slices.Contains(p.Roles, r) {
			return true
		}
	}
	return false
}

// Actor is the human-readable identity stored in audit fields.
func (p *Principal) Actor() string {
	if p.Username != "" {
		return p.Username
	}
	return p.Subject
}

// GetPrincipal returns the principal set by the JWT middleware, or nil.
func GetPrincipal(c *fiber.Ctx) *Principal {
	p, _ := c.Locals("principal").(*Principal)
	return p
}

// RealmKeys validates tokens of one realm.
type RealmKeys struct {
	Realm   string
	Issuer  string
	JWKSURL string
}

type jwksKey struct {
	Kid string `json:"kid"`
	Kty string `json:"kty"`
	Use string `json:"use"`
	N   string `json:"n"`
	E   string `json:"e"`
}

// keyCache holds the RSA signing keys of one realm.
type keyCache struct {
	realm   RealmKeys
	client  *http.Client
	mu      sync.RWMutex
	keys    map[string]*rsa.PublicKey
	fetched time.Time
	tried   time.Time
}

// minRefreshInterval stops a flood of tokens with unknown kids from turning
// into a flood of JWKS requests.
const minRefreshInterval = 30 * time.Second

func (k *keyCache) refresh() error {
	k.mu.Lock()
	if time.Since(k.tried) < minRefreshInterval {
		k.mu.Unlock()
		return nil
	}
	k.tried = time.Now()
	k.mu.Unlock()

	resp, err := k.client.Get(k.realm.JWKSURL)
	if err != nil {
		return fmt.Errorf("jwks fetch %s: %w", k.realm.Realm, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("jwks fetch %s: status %d", k.realm.Realm, resp.StatusCode)
	}

	var body struct {
		Keys []jwksKey `json:"keys"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return fmt.Errorf("jwks decode %s: %w", k.realm.Realm, err)
	}
	keys := make(map[string]*rsa.PublicKey, len(body.Keys))
	for _, jk := range body.Keys {
		if jk.Kty != "RSA" || (jk.Use != "" && jk.Use != "sig") {
			continue
		}
		pub, err := parseRSAPublicKey(jk.N, jk.E)
		if err != nil {
			continue
		}
		keys[jk.Kid] = pub
	}

	k.mu.Lock()
	k.keys = keys
	k.fetched = time.Now()
	k.mu.Unlock()
	return nil
}

func (k *keyCache) get(kid string) (*rsa.PublicKey, bool) {
	k.mu.RLock()
	defer k.mu.RUnlock()
	pub, ok := k.keys[kid]
	return pub, ok
}

func parseRSAPublicKey(nStr, eStr string) (*rsa.PublicKey, error) {
	nBytes, err := base64.RawURLEncoding.DecodeString(nStr)
	if err != nil {
		return nil, err
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(eStr)
	if err != nil {
		return nil, err
	}
	e := new(big.Int).SetBytes(eBytes)
	if !e.IsInt64() || e.Int64() > 1<<31-1 {
		return nil, errors.New("invalid RSA exponent")
	}
	return &rsa.PublicKey{N: new(big.Int).SetBytes(nBytes), E: int(e.Int64())}, nil
}

// Validator verifies Keycloak access tokens from any configured realm.
type Validator struct {
	byIssuer       map[string]*keyCache
	allowedClients []string
	webClient      string
	tabletClient   string
}

// Default client IDs of the web app and the tablet app.
const (
	DefaultWebClient    = "securepatrol-web"
	DefaultTabletClient = "securepatrol-tablet"
)

// NewValidator builds a validator and starts an hourly key refresh. Keycloak
// being unreachable at startup is not fatal: keys are fetched on first use.
// Roles are bound to the default web/tablet clients; see BindClients.
func NewValidator(realms []RealmKeys, allowedClients []string, log zerolog.Logger) *Validator {
	v := &Validator{
		byIssuer: map[string]*keyCache{}, allowedClients: allowedClients,
		webClient: DefaultWebClient, tabletClient: DefaultTabletClient,
	}
	client := &http.Client{Timeout: 10 * time.Second}
	for _, r := range realms {
		kc := &keyCache{realm: r, client: client}
		if err := kc.refresh(); err != nil {
			log.Warn().Err(err).Str("realm", r.Realm).Msg("initial JWKS fetch failed; will retry on demand")
		}
		v.byIssuer[r.Issuer] = kc
	}
	go func() {
		for range time.Tick(time.Hour) {
			for _, kc := range v.byIssuer {
				kc.mu.Lock()
				kc.tried = time.Time{}
				kc.mu.Unlock()
				if err := kc.refresh(); err != nil {
					log.Warn().Err(err).Str("realm", kc.realm.Realm).Msg("JWKS refresh failed")
				}
			}
		}
	}()
	return v
}

// BindClients sets which client may carry which roles: web roles (admin,
// supervisor, hr, client-readonly, platform-admin) only count in tokens issued
// to the web client, the device role only in tokens of the tablet client.
// Roles a token carries for the wrong client are dropped, so e.g. a web user
// who logs in through the tablet client's password grant (skipping OTP) gets
// no roles at all.
func (v *Validator) BindClients(web, tablet string) {
	if web != "" {
		v.webClient = web
	}
	if tablet != "" {
		v.tabletClient = tablet
	}
}

// Parse validates a raw token and returns its principal.
func (v *Validator) Parse(tokenStr string) (*Principal, error) {
	var realm *keyCache
	token, err := jwt.Parse(tokenStr, func(t *jwt.Token) (interface{}, error) {
		iss, _ := t.Claims.GetIssuer()
		kc, ok := v.byIssuer[iss]
		if !ok {
			return nil, fmt.Errorf("untrusted issuer %q", iss)
		}
		realm = kc
		kid, _ := t.Header["kid"].(string)
		if pub, ok := kc.get(kid); ok {
			return pub, nil
		}
		_ = kc.refresh()
		if pub, ok := kc.get(kid); ok {
			return pub, nil
		}
		return nil, fmt.Errorf("unknown kid %q", kid)
	},
		jwt.WithValidMethods([]string{"RS256", "RS384", "RS512"}),
		jwt.WithExpirationRequired(),
		jwt.WithLeeway(30*time.Second),
	)
	if err != nil || !token.Valid {
		return nil, fmt.Errorf("invalid token: %w", err)
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return nil, errors.New("invalid claims")
	}
	// Keycloak marks access tokens "Bearer"; ID, refresh and offline tokens
	// carry other types and must not be accepted as credentials.
	if typ, _ := claims["typ"].(string); typ != "Bearer" {
		return nil, fmt.Errorf("token type %q is not an access token", typ)
	}

	p := &Principal{Realm: realm.realm.Realm}
	p.Subject, _ = claims["sub"].(string)
	p.Username, _ = claims["preferred_username"].(string)
	p.ClientID, _ = claims["azp"].(string)
	if p.Subject == "" {
		return nil, errors.New("token has no subject")
	}
	if len(v.allowedClients) > 0 && !slices.Contains(v.allowedClients, p.ClientID) {
		return nil, fmt.Errorf("token issued to client %q is not accepted", p.ClientID)
	}
	p.Roles = v.bindRoles(p.ClientID, extractRoles(claims))
	if at, ok := claims["auth_time"].(float64); ok && at > 0 {
		p.AuthTime = time.Unix(int64(at), 0)
	}
	if p.ClientID == v.webClient {
		org, has := claims["client_org"]
		p.SetAccessClaims(claims["sites"], org, has)
	}
	return p, nil
}

// bindRoles keeps only the roles that are valid for the issuing client.
func (v *Validator) bindRoles(clientID string, roles []string) []string {
	out := []string{}
	for _, r := range roles {
		switch {
		case r == RoleDevice && clientID == v.tabletClient:
		case slices.Contains(webRoles, r) && clientID == v.webClient:
		default:
			continue
		}
		out = append(out, r)
	}
	return out
}

// extractRoles reads realm roles from the flat "roles" claim (our realm
// mapper) and from Keycloak's default realm_access.roles.
func extractRoles(claims jwt.MapClaims) []string {
	var roles []string
	add := func(v any) {
		list, _ := v.([]interface{})
		for _, r := range list {
			if s, ok := r.(string); ok && !slices.Contains(roles, s) {
				roles = append(roles, s)
			}
		}
	}
	add(claims["roles"])
	if ra, ok := claims["realm_access"].(map[string]interface{}); ok {
		add(ra["roles"])
	}
	return roles
}

// claimList splits a string or list claim into its values.
func claimList(v any) []string {
	split := func(s string) []string {
		return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' })
	}
	switch t := v.(type) {
	case string:
		return split(t)
	case []interface{}:
		var out []string
		for _, e := range t {
			if s, ok := e.(string); ok {
				out = append(out, split(s)...)
			}
		}
		return out
	}
	return nil
}

// extractSites reads the "sites" claim: a list of site UUIDs or a single
// string (a single-valued attribute mapper). Invalid entries are dropped,
// but any non-empty claim restricts the principal.
func extractSites(v any) ([]string, bool) {
	raw := claimList(v)
	if len(raw) == 0 {
		return nil, false
	}
	out := []string{}
	for _, s := range raw {
		u, err := uuid.Parse(strings.TrimSpace(s))
		if err != nil {
			continue
		}
		if id := u.String(); !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out, true
}

// JWT returns a Fiber middleware that requires a valid bearer token and sets
// the principal (plus legacy "userID"/"username"/"roles" locals).
func JWT(v *Validator) fiber.Handler {
	return func(c *fiber.Ctx) error {
		authHeader := c.Get(fiber.HeaderAuthorization)
		if !strings.HasPrefix(authHeader, "Bearer ") {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "missing or malformed Authorization header"})
		}
		p, err := v.Parse(strings.TrimPrefix(authHeader, "Bearer "))
		if err != nil {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "invalid token"})
		}
		c.Locals("principal", p)
		c.Locals("userID", p.Subject)
		c.Locals("username", p.Username)
		c.Locals("roles", p.Roles)
		return c.Next()
	}
}

// RequirePlatformAdmin allows install-wide actions (channel settings,
// backups) only for the platform-admin role, and — when realms is not empty —
// only for platform admins of those realms.
func RequirePlatformAdmin(realms []string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		p := GetPrincipal(c)
		if p == nil || !p.HasRole(RolePlatformAdmin) || (len(realms) > 0 && !slices.Contains(realms, p.Realm)) {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
				"error": "install-wide settings need the platform-admin role", "code": "platform_admin_required",
			})
		}
		return c.Next()
	}
}

// RequirePlatformAdminFreshOTP guards install-wide destructive ops
// (TAQ-37 Part 2 PR 4): platform-admin role AND a primary auth within
// `window` minutes AND a non-empty PLATFORM_ADMIN_REALMS. The auth_time
// claim is set by Keycloak on sign-in (including OTP), so a token older
// than `window` fails even if the bearer re-fetches it. Nothing unlocks
// the gate when realms is empty: an install that never configured it
// must stay closed to web-triggered updates (design §2.1.3).
func RequirePlatformAdminFreshOTP(realms []string, window time.Duration) fiber.Handler {
	return func(c *fiber.Ctx) error {
		p := GetPrincipal(c)
		if p == nil || !p.HasRole(RolePlatformAdmin) || len(realms) == 0 || !slices.Contains(realms, p.Realm) {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
				"error": "platform-admin + a fresh OTP sign-in required", "code": "platform_admin_required",
			})
		}
		if p.AuthTime.IsZero() || time.Since(p.AuthTime) > window {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
				"error": "sign in again with your OTP to continue", "code": "fresh_otp_required",
			})
		}
		return c.Next()
	}
}

// RequireRoles allows the request only when the principal has one of roles.
func RequireRoles(roles ...string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		p := GetPrincipal(c)
		if p == nil || !p.HasRole(roles...) {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "forbidden"})
		}
		return c.Next()
	}
}
