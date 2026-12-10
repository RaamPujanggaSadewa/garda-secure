import { describe, expect, it } from 'vitest'
import { CAPABILITIES, FRESH_OTP_WINDOW_MS, can, canSeeMedia, canStartUpdate, mediaKindOf, primaryRole, type Capability, type Role } from './roles'

const ROLES: Role[] = ['admin', 'supervisor', 'hr', 'client-readonly', 'platform-admin']

/** Expected matrix (docs/api.md route roles + D-025/D-032). */
const EXPECTED: Record<Capability, Role[]> = {
  viewDashboard: ['admin', 'supervisor', 'hr', 'client-readonly'],
  viewAttendance: ['admin', 'supervisor', 'hr', 'client-readonly'],
  viewSchedules: ['admin', 'supervisor', 'hr'],
  viewGuards: ['admin', 'supervisor', 'hr'],
  viewPatrol: ['admin', 'supervisor', 'client-readonly'],
  viewIncidents: ['admin', 'supervisor', 'client-readonly'],
  viewReports: ['admin', 'supervisor', 'hr', 'client-readonly'],
  viewSites: ['admin', 'supervisor', 'hr', 'client-readonly'],
  viewSettings: ['admin', 'platform-admin'],
  viewSetup: ['admin'],
  viewAudit: ['admin'],
  reviewFlags: ['admin', 'supervisor'],
  viewNotifications: ['admin', 'supervisor', 'hr', 'client-readonly', 'platform-admin'],
  manageRealmSettings: ['admin'],
  managePlatform: ['platform-admin'],
  reviewAttendance: ['admin', 'supervisor'],
  overrideAttendance: ['admin'],
  editSchedules: ['admin'],
  editGuards: ['admin'],
  editRoutes: ['admin'],
  manageIncidents: ['admin', 'supervisor'],
  viewSos: ['admin', 'supervisor'],
  viewDefects: ['admin', 'supervisor'],
  viewVisitors: ['admin', 'supervisor'],
  viewSelfies: ['admin', 'supervisor', 'hr'],
  viewFieldPhotos: ['admin', 'supervisor'],
  viewIncidentPhotos: ['admin', 'supervisor', 'client-readonly'],
  reportAttendanceDaily: ['admin', 'supervisor', 'hr', 'client-readonly'],
  reportAttendanceMonthly: ['admin', 'supervisor', 'hr', 'client-readonly'],
  reportPatrol: ['admin', 'supervisor', 'client-readonly'],
  reportIncidents: ['admin', 'supervisor', 'client-readonly'],
  reportKpi: ['admin', 'supervisor', 'hr'],
  reportScorecard: ['admin', 'supervisor', 'hr', 'client-readonly'],
  exportProofPack: ['admin', 'supervisor'],
  manageSites: ['admin'],
  manageUsers: ['admin'],
  manageDeviceAccounts: ['admin'],
  resetDevice: ['admin', 'platform-admin'],
  viewAttendanceHistory: ['admin', 'supervisor', 'hr'],
  viewVisitorDetail: ['admin', 'supervisor'],
  startUpdate: ['platform-admin'],
}

describe('capability matrix', () => {
  it('covers every capability', () => {
    expect(Object.keys(CAPABILITIES).sort()).toEqual(Object.keys(EXPECTED).sort())
  })

  for (const cap of Object.keys(EXPECTED) as Capability[]) {
    it(`${cap}`, () => {
      for (const role of ROLES) expect(can([role], cap), `${role} → ${cap}`).toBe(EXPECTED[cap].includes(role))
    })
  }

  it('grants nothing without a known role', () => {
    for (const cap of Object.keys(EXPECTED) as Capability[]) {
      expect(can([], cap)).toBe(false)
      expect(can(['device', 'offline_access'], cap)).toBe(false)
    }
  })

  it('combines roles (operator holding admin + platform-admin)', () => {
    expect(can(['admin', 'platform-admin'], 'managePlatform')).toBe(true)
    expect(can(['admin', 'platform-admin'], 'manageRealmSettings')).toBe(true)
  })

  it('keeps realm admins away from install-wide settings', () => {
    expect(can(['admin'], 'managePlatform')).toBe(false)
  })

  it('keeps user and tablet-account management with realm admins (F1)', () => {
    expect(can(['platform-admin'], 'manageUsers')).toBe(false)
    expect(can(['admin', 'platform-admin'], 'manageUsers')).toBe(true)
    expect(can(['supervisor'], 'manageDeviceAccounts')).toBe(false)
  })
})

describe('photo access by kind', () => {
  it('parses the kind from object keys', () => {
    expect(mediaKindOf('sites/s1/selfie/abc.jpg')).toBe('selfie')
    expect(mediaKindOf('sites/s1/incident/abc.jpg')).toBe('incident')
    expect(mediaKindOf('sites/s1/weird/abc.jpg')).toBeUndefined()
    expect(mediaKindOf(undefined)).toBeUndefined()
  })

  it('hides selfies from client-readonly', () => {
    expect(canSeeMedia(['client-readonly'], 'selfie')).toBe(false)
    expect(canSeeMedia(['hr'], 'selfie')).toBe(true)
    expect(canSeeMedia(['client-readonly'], 'incident')).toBe(true)
    expect(canSeeMedia(['client-readonly'], 'checkpoint')).toBe(true)
  })

  it('limits visitor and defect photos to operations', () => {
    expect(canSeeMedia(['hr'], 'visitor')).toBe(false)
    expect(canSeeMedia(['hr'], 'defect')).toBe(false)
    expect(canSeeMedia(['supervisor'], 'visitor')).toBe(true)
  })

  it('lets the API decide for unknown kinds', () => {
    expect(canSeeMedia(['client-readonly'], undefined)).toBe(true)
  })
})

describe('primaryRole', () => {
  it('picks the most privileged role', () => {
    expect(primaryRole(['hr', 'admin'])).toBe('admin')
    expect(primaryRole(['admin', 'platform-admin'])).toBe('platform-admin')
    expect(primaryRole(['offline_access'])).toBeUndefined()
  })
})

describe('canStartUpdate (TAQ-37 Part 2 PR 5, D-118)', () => {
  const now = 1_700_000_000_000

  it('shows the button to platform-admin within the fresh-OTP window', () => {
    expect(canStartUpdate(['platform-admin'], now - 5 * 60_000, now)).toBe(true)
    expect(canStartUpdate(['platform-admin'], now, now)).toBe(true)
  })

  it('hides it when the OTP is older than 10 minutes', () => {
    expect(canStartUpdate(['platform-admin'], now - FRESH_OTP_WINDOW_MS - 1, now)).toBe(false)
  })

  it('hides it without the platform-admin role', () => {
    expect(canStartUpdate(['admin'], now, now)).toBe(false)
    expect(canStartUpdate(['supervisor', 'hr'], now, now)).toBe(false)
  })

  it('hides it when auth_time is missing', () => {
    expect(canStartUpdate(['platform-admin'], undefined, now)).toBe(false)
  })
})
