/**
 * Guided onboarding (TAQ-36): which steps are finished. Everything is read from
 * the server's data, so the wizard resumes on any browser; only the choices the
 * server cannot hold are saved in this one.
 */
import { readStored, writeStored } from './storage'
import type { Device, Guard, PatrolRoute, SessionSummary, Site } from '../types'

export type StepKey = 'client' | 'site' | 'route' | 'guard' | 'tablet' | 'qr' | 'patrol'

export interface OnboardingInput {
  /** The caller may group a new location under a client company. */
  clients: boolean
  /** A client company (or "none") was picked for the location to come. */
  clientDecided: boolean
  /** The location being set up; null until it exists. */
  site: Site | null
  routes: PatrolRoute[]
  guards: Guard[]
  devices: Device[]
  sessions: SessionSummary[]
  /** Routes whose QR sheet was sent to print in this browser. */
  printed: string[]
}

/** Routes a tablet can patrol. */
export const usableRoutes = (routes: PatrolRoute[]) => routes.filter((r) => r.active && r.checkpoints.length > 0)

export function onboardingSteps(i: OnboardingInput): { key: StepKey; done: boolean }[] {
  const routes = new Set(usableRoutes(i.routes).map((r) => r.id))
  const scanned = i.sessions.filter((s) => routes.has(s.route_id) && s.scanned_count > 0)
  const steps: { key: StepKey; done: boolean }[] = [
    { key: 'client', done: i.clientDecided || !!i.site },
    { key: 'site', done: !!i.site },
    { key: 'route', done: routes.size > 0 },
    { key: 'guard', done: i.guards.some((g) => g.status === 'active' && g.has_pin) },
    { key: 'tablet', done: i.devices.some((d) => d.status === 'active' && d.site_id === i.site?.id) },
    { key: 'qr', done: scanned.length > 0 || i.printed.some((id) => routes.has(id)) },
    { key: 'patrol', done: scanned.some((s) => s.status === 'completed') },
  ]
  return i.clients ? steps : steps.slice(1)
}

/** "Set up a new location" was pressed: what was selected and what existed then. */
export interface NewSiteFlag {
  from: string
  known: string[]
}

/**
 * Whether the flag still applies. It does not once the user picks a location in
 * the selector, or one `appeared` (created elsewhere, or the response was lost).
 */
export function newSiteState(flag: NewSiteFlag, selectedId: string, siteIds: string[]): { holds: boolean; appeared?: string } {
  const appeared = siteIds.find((id) => !flag.known.includes(id))
  if (appeared) return { holds: false, appeared }
  return { holds: selectedId === flag.from }
}

export interface SavedOnboarding {
  /** Setting up another location: ignore the selected one until it exists. */
  newSite?: NewSiteFlag
  /** Client company for the new location; null = none, absent = not decided. */
  client?: string | null
  printed: string[]
}

const key = (realm: string) => `sp.onboarding.${realm}`

export function readSaved(realm: string): SavedOnboarding {
  try {
    const v = JSON.parse(readStored(key(realm)) ?? '') as Partial<SavedOnboarding>
    const out: SavedOnboarding = { ...(typeof v === 'object' ? v : {}), printed: Array.isArray(v?.printed) ? v.printed : [] }
    if (!Array.isArray(out.newSite?.known)) delete out.newSite
    return out
  } catch {
    return { printed: [] }
  }
}

export function writeSaved(realm: string, saved: SavedOnboarding): void {
  writeStored(key(realm), JSON.stringify(saved))
}
