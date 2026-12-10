import Keycloak from 'keycloak-js'
import { config } from './config'
import { readStored, STORAGE_KEYS, writeStored } from './lib/storage'

/**
 * One Keycloak realm per client company (D-005). The realm is chosen before
 * Keycloak is initialised; with a single configured realm it is implicit.
 *
 * Realm list leak (D-113 / TAQ-25): after enabling client companies, operators
 * trim KEYCLOAK_REALMS to the vendor realm only so the login picker does not
 * enumerate every customer. Dedicated-realm customers reach their own login by
 * deep link `?realm=<id>`; Keycloak enforces authentication for that realm, so
 * accepting an unlisted id here is safe.
 */

let keycloak: Keycloak | null = null
let currentRealm = ''

/** URL-safe realm id (Keycloak accepts letters, digits, dashes and underscores). */
const REALM_ID_RE = /^[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}$/

/** Realm id from `?realm=<id>` in the current URL, or null when absent or malformed. */
export function realmFromURL(search: string = typeof window === 'undefined' ? '' : window.location.search): string | null {
  try {
    const raw = new URLSearchParams(search).get('realm')
    if (!raw) return null
    const id = raw.trim()
    return REALM_ID_RE.test(id) ? id : null
  } catch {
    return null
  }
}

/** Realm to use without asking, or null when the user must choose. */
export function resolveRealm(): string | null {
  if (config.demo) return 'demo'
  const deepLink = realmFromURL()
  if (deepLink) return deepLink
  const stored = readStored(STORAGE_KEYS.realm)
  if (stored && config.realms.some((r) => r.id === stored)) return stored
  if (config.realms.length === 1) return config.realms[0].id
  return null
}

/** Human label for a realm: the configured label, else the id itself. */
export function realmLabel(id: string): string {
  return config.realms.find((r) => r.id === id)?.label ?? id
}

export function rememberRealm(realm: string | null): void {
  writeStored(STORAGE_KEYS.realm, realm)
}

let initPromise: { realm: string; promise: Promise<boolean> } | null = null

/**
 * Initialises Keycloak for the realm (login-required). Repeated calls for the
 * same realm share one initialisation (React StrictMode runs effects twice).
 */
export function initKeycloak(realm: string): Promise<boolean> {
  if (config.demo) {
    currentRealm = realm
    return Promise.resolve(true)
  }
  if (initPromise && initPromise.realm === realm) return initPromise.promise
  currentRealm = realm
  const instance = new Keycloak({ url: config.keycloakUrl, realm, clientId: config.keycloakClientId })
  keycloak = instance
  // CSP (WEB-2): no session-check iframe and no silent check-sso, so keycloak-js
  // creates no iframes at all, not even its third-party-cookie check (frame-src
  // 'self' would allow a same-origin one). The config object (url + realm)
  // means no discovery fetch; token calls go to KEYCLOAK_URL, which must be
  // same-origin (connect-src 'self'). keycloak-js 26 computes PKCE with Web
  // Crypto, so it needs a secure context (HTTPS or localhost).
  const promise = instance
    .init({ onLoad: 'login-required', checkLoginIframe: false, pkceMethod: 'S256' })
    .then((authenticated) => {
      instance.onTokenExpired = () => {
        instance
          .updateToken(30)
          .catch(() => instance.login())
          .catch(redirectFailed)
      }
      return authenticated
    })
    .catch((err: unknown) => {
      initPromise = null
      throw err instanceof Error ? err : new Error(String((err as { error?: string })?.error ?? 'Keycloak init failed'))
    })
  initPromise = { realm, promise }
  return promise
}

function kc(): Keycloak | null {
  return keycloak
}

/** login()/logout() only redirect; since keycloak-js 26 they are async. */
function redirectFailed(err: unknown): void {
  console.error('Keycloak redirect failed', err)
}

/** Returns a fresh access token, refreshing it when it expires within 30 s. */
export async function freshToken(): Promise<string | undefined> {
  if (config.demo) return undefined
  const k = kc()
  if (!k) return undefined
  try {
    await k.updateToken(30)
  } catch {
    // Refresh token expired — the 401 handler sends the user to login.
  }
  return k.token
}

export function login(): void {
  kc()?.login().catch(redirectFailed)
}

/** Demo mode: the role chosen in the demo bar (default admin). */
export function demoRole(): string {
  return readStored(STORAGE_KEYS.demoRole) || 'admin'
}

export function getUserRoles(): string[] {
  if (config.demo) return [demoRole()]
  const k = kc()
  if (!k) return []
  const flat = k.tokenParsed?.['roles']
  const fromClaim = Array.isArray(flat) ? flat.filter((r): r is string => typeof r === 'string') : []
  return Array.from(new Set([...fromClaim, ...(k.realmAccess?.roles ?? [])]))
}

export function getUsername(): string {
  if (config.demo) return `demo.${demoRole()}`
  const p = kc()?.tokenParsed
  return ((p?.['preferred_username'] ?? p?.['name'] ?? '') as string) || ''
}

export function getRealm(): string {
  return currentRealm
}

const demoLoadedAt = Date.now()

/**
 * Unix ms of the last primary sign-in (Keycloak `auth_time` claim, OIDC).
 * Used by the fresh-OTP gate (D-118): the backend 403s on a stale `auth_time`.
 * Demo mode has no Keycloak, so a freshly loaded tab is the equivalent of a
 * freshly signed-in token.
 */
export function getAuthTime(): number | undefined {
  if (config.demo) return demoLoadedAt
  const at = kc()?.tokenParsed?.['auth_time']
  return typeof at === 'number' && at > 0 ? at * 1000 : undefined
}

export function logout(): void {
  if (config.demo) return window.location.reload()
  kc()?.logout({ redirectUri: window.location.origin + '/' }).catch(redirectFailed)
}

/** Logs out and forgets the chosen organisation so the picker shows again. */
export function switchOrganisation(): void {
  rememberRealm(null)
  logout()
}
