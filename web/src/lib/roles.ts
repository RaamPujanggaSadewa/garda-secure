/**
 * Role → capability matrix, mirroring the route roles in docs/api.md.
 * Pages and navigation consult `can(roles, capability)`.
 *
 * `platform-admin` is the install-wide operator (D-025, D-032): channel
 * settings, backups and ops alerts. A realm `admin` administers only its own
 * realm; the operator usually holds both roles.
 */

export type Role = 'admin' | 'supervisor' | 'hr' | 'client-readonly' | 'platform-admin'

export const WEB_ROLES: readonly Role[] = ['admin', 'supervisor', 'hr', 'client-readonly', 'platform-admin']

const ADMIN: Role[] = ['admin']
const PLATFORM: Role[] = ['platform-admin']
const OPS: Role[] = ['admin', 'supervisor']
const OPS_CLIENT: Role[] = ['admin', 'supervisor', 'client-readonly']
const STAFF: Role[] = ['admin', 'supervisor', 'hr']
const WEB: Role[] = ['admin', 'supervisor', 'hr', 'client-readonly']

export const CAPABILITIES = {
  // pages
  viewDashboard: WEB,
  viewAttendance: WEB,
  viewSchedules: STAFF,
  viewGuards: STAFF,
  viewPatrol: OPS_CLIENT,
  viewIncidents: OPS_CLIENT,
  viewReports: WEB,
  /**
   * The site list (GET /sites). `platform-admin` is install-wide with no
   * sites of its own (D-032, D-068), so an operator-only user never asks.
   */
  viewSites: WEB,
  /** Settings page: realm sections (admin) and install-wide sections (platform-admin). */
  viewSettings: ['admin', 'platform-admin'] as Role[],
  viewSetup: ADMIN,
  viewAudit: ADMIN,
  /** Fraud-signal dashboard: list plausibility flags and mark them reviewed (GET /flags, POST /flags/review). */
  reviewFlags: OPS,
  /** Own push notifications (/notifications): every web role. */
  viewNotifications: [...WEB, 'platform-admin'] as Role[],
  // settings sections
  manageRealmSettings: ADMIN,
  /** Channels, backups, ops alerts and the ops delivery log (install-wide). */
  managePlatform: PLATFORM,
  // attendance
  reviewAttendance: OPS,
  overrideAttendance: ADMIN,
  // schedules / guards
  editSchedules: ADMIN,
  editGuards: ADMIN,
  // patrol
  editRoutes: ADMIN,
  // incidents, SOS, defects, visitors
  manageIncidents: OPS,
  viewSos: OPS,
  viewDefects: OPS,
  viewVisitors: OPS,
  // photos by kind (GET /media/url, docs/api.md)
  viewSelfies: STAFF,
  viewFieldPhotos: OPS,
  viewIncidentPhotos: OPS_CLIENT,
  // reports
  reportAttendanceDaily: WEB,
  reportAttendanceMonthly: WEB,
  reportPatrol: OPS_CLIENT,
  reportIncidents: OPS_CLIENT,
  reportKpi: STAFF,
  /** SLA and compliance scorecard (GET /reports/scorecard); who may set targets comes from the response. */
  reportScorecard: WEB,
  /** Signed monthly proof pack and the chain export bundle (GET /sites/:id/proof-pack, /chain/export): same roles. */
  exportProofPack: OPS,
  // site creation
  manageSites: ADMIN,
  // people & access (F1): web users and tablet accounts of the realm
  manageUsers: ADMIN,
  manageDeviceAccounts: ADMIN,
  /** Reset a device back to pending (re-pairing). */
  resetDevice: ['admin', 'platform-admin'] as Role[],
  /** Attendance override history (GET /attendance/:id/history). */
  viewAttendanceHistory: STAFF,
  /** Full visitor ID number + photos (GET /visitors/:id, audited). */
  viewVisitorDetail: OPS,
  /**
   * Trigger a web-driven system update (TAQ-37 Part 2, D-118). The role is the
   * necessary condition; the button is shown only when the OTP sign-in is
   * fresh too — see `canStartUpdate` below.
   */
  startUpdate: PLATFORM,
} satisfies Record<string, Role[]>

export type Capability = keyof typeof CAPABILITIES

export function can(roles: readonly string[], cap: Capability): boolean {
  return CAPABILITIES[cap].some((r) => roles.includes(r))
}

/** Photo kinds of `sites/<site>/<kind>/<id>.<ext>` object keys. */
export type MediaKind = 'selfie' | 'checkpoint' | 'incident' | 'defect' | 'visitor'

const MEDIA_CAP: Record<MediaKind, Capability> = {
  selfie: 'viewSelfies',
  visitor: 'viewFieldPhotos',
  defect: 'viewFieldPhotos',
  incident: 'viewIncidentPhotos',
  checkpoint: 'viewIncidentPhotos',
}

/** Kind of a stored photo key, or undefined for an unexpected key. */
export function mediaKindOf(key: string | null | undefined): MediaKind | undefined {
  const kind = key?.split('/')[2]
  return kind && kind in MEDIA_CAP ? (kind as MediaKind) : undefined
}

/**
 * Whether the roles may open a photo of this kind (the API answers 403
 * `media_forbidden` otherwise). Unknown kinds are allowed — the API decides.
 */
export function canSeeMedia(roles: readonly string[], kind: MediaKind | undefined): boolean {
  return kind ? can(roles, MEDIA_CAP[kind]) : true
}

/** The role shown in the user menu (most privileged first). */
export function primaryRole(roles: readonly string[]): Role | undefined {
  const order: Role[] = ['platform-admin', 'admin', 'supervisor', 'hr', 'client-readonly']
  return order.find((r) => roles.includes(r))
}

/**
 * Fresh-OTP window (ms) matching the backend's `UPDATE_FRESH_OTP_WINDOW`
 * default (D-118). A token older than this fails the backend gate; the
 * button is hidden client-side so the operator sees "sign in again" before
 * a 403, not after. A new sign-in refreshes `auth_time`.
 */
export const FRESH_OTP_WINDOW_MS = 10 * 60 * 1000

/**
 * Whether to show the *Prepare update* button (TAQ-37 Part 2 PR 5). Requires
 * `platform-admin` AND a Keycloak `auth_time` within `FRESH_OTP_WINDOW_MS`.
 * `authTimeMs` is `undefined` when the token has no `auth_time` claim; the
 * backend's gate 403s on that too, so we hide the button.
 */
export function canStartUpdate(roles: readonly string[], authTimeMs: number | undefined, now: number = Date.now()): boolean {
  if (!can(roles, 'startUpdate')) return false
  if (authTimeMs === undefined) return false
  return now - authTimeMs <= FRESH_OTP_WINDOW_MS
}
