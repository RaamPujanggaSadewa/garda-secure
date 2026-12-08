import { describe, expect, it } from 'vitest'
import { newSiteState, onboardingSteps, readSaved, writeSaved, type OnboardingInput } from './onboarding'
import type { Device, Guard, PatrolRoute, SessionSummary, Site } from '../types'

const site = { id: 's1', name: 'Gudang' } as Site
const route = (over: Partial<PatrolRoute> = {}) => ({ id: 'r1', active: true, checkpoints: [{ id: 'c1' }], ...over }) as PatrolRoute
const guard = (over: Partial<Guard> = {}) => ({ id: 'g1', status: 'active', has_pin: true, ...over }) as Guard
const device = (over: Partial<Device> = {}) => ({ id: 'd1', status: 'active', site_id: 's1', ...over }) as Device
const session = (over: Partial<SessionSummary> = {}) => ({ route_id: 'r1', status: 'completed', scanned_count: 1, ...over }) as SessionSummary

const input = (over: Partial<OnboardingInput> = {}): OnboardingInput => ({
  clients: false, clientDecided: false, site: null, routes: [], guards: [], devices: [], sessions: [], printed: [], ...over,
})
const done = (i: OnboardingInput) => onboardingSteps(i).filter((s) => s.done).map((s) => s.key)

describe('onboarding steps', () => {
  it('leaves the client step out when client companies are not available', () => {
    expect(onboardingSteps(input()).map((s) => s.key)).toEqual(['site', 'route', 'guard', 'tablet', 'qr', 'patrol'])
    expect(onboardingSteps(input({ clients: true }))[0]).toEqual({ key: 'client', done: false })
  })

  it('counts the client step done once decided, or once the location exists', () => {
    expect(done(input({ clients: true, clientDecided: true }))).toEqual(['client'])
    expect(done(input({ clients: true, site }))).toEqual(['client', 'site'])
  })

  it('needs an active route with a checkpoint, a guard with a PIN and a tablet at this location', () => {
    const half = input({ site, routes: [route({ active: false }), route({ id: 'r2', checkpoints: [] })], guards: [guard({ has_pin: false }), guard({ status: 'inactive' })], devices: [device({ site_id: 'other' }), device({ status: 'pending' })] })
    expect(done(half)).toEqual(['site'])
    expect(done(input({ site, routes: [route()], guards: [guard()], devices: [device()] }))).toEqual(['site', 'route', 'guard', 'tablet'])
  })

  it('marks the QR codes done when printed here, or when one was already scanned', () => {
    expect(done(input({ site, routes: [route()], printed: ['r1'] }))).toContain('qr')
    expect(done(input({ site, routes: [route()], sessions: [session({ status: 'in_progress' })] }))).toContain('qr')
    expect(done(input({ site, routes: [route()], printed: ['gone'] }))).not.toContain('qr')
  })

  it('finishes only with a completed patrol that scanned something on an active route', () => {
    const base = { site, routes: [route()] }
    for (const s of [session({ status: 'in_progress' }), session({ status: 'abandoned' }), session({ scanned_count: 0 }), session({ route_id: 'gone' })]) {
      expect(done(input({ ...base, sessions: [s] }))).not.toContain('patrol')
    }
    expect(done(input({ ...base, sessions: [session()] }))).toContain('patrol')
  })
})

describe('the "set up a new location" flag', () => {
  const flag = { from: 'a', known: ['a', 'b'] }
  it('holds while the same location is selected and none appeared', () => {
    expect(newSiteState(flag, 'a', ['a', 'b'])).toEqual({ holds: true })
    expect(newSiteState(flag, 'a', ['a'])).toEqual({ holds: true })
  })
  it('is dropped when the selector changes, or a location appears (which is then the one)', () => {
    expect(newSiteState(flag, 'b', ['a', 'b'])).toEqual({ holds: false })
    expect(newSiteState(flag, 'a', ['a', 'b', 'c'])).toEqual({ holds: false, appeared: 'c' })
  })
})

describe('saved onboarding progress', () => {
  it('is kept per organisation and survives garbage', () => {
    const value = { newSite: { from: 's1', known: ['s1'] }, client: null, printed: ['r1'] }
    writeSaved('a', value)
    expect(readSaved('a')).toEqual(value)
    expect(readSaved('b')).toEqual({ printed: [] })
    window.localStorage.setItem('sp.onboarding.b', '{not json')
    expect(readSaved('b')).toEqual({ printed: [] })
    window.localStorage.setItem('sp.onboarding.b', '"text"')
    expect(readSaved('b')).toEqual({ printed: [] })
    window.localStorage.setItem('sp.onboarding.b', '{"newSite":true}')
    expect(readSaved('b')).toEqual({ printed: [] })
  })
})
