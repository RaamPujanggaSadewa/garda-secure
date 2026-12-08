import { useCallback, useEffect, useRef, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Bell, BellRing, MapPin, Siren, Volume2, VolumeX } from 'lucide-react'
import apiClient from '../api/client'
import { useSite } from '../context/site'
import { useActiveSos } from '../hooks/useActiveSos'
import { useAuth } from '../hooks/useAuth'
import { useI18n } from '../i18n/context'
import { beep, flashTitle, notificationPermission, notify, requestNotifications, unlockAudio } from '../lib/alarm'
import { readStored, STORAGE_KEYS, writeStored } from '../lib/storage'
import { formatDateTime, mapsUrl } from '../lib/time'
import { useErrorToast, useToast } from './toast/context'
import { Button } from './ui/Button'
import type { SosAlert } from '../types'

const BEEP_EVERY_MS = 3_000
const FLASH_EVERY_MS = 1_000
// Rows shown before "+N": fewer on a phone, where the banner would cover the page (TAQ-61).
const PHONE_ROWS = 2
const DESKTOP_ROWS = 5
const HEADER_BUTTON =
  'inline-flex h-8 min-w-8 items-center justify-center gap-1.5 rounded-lg bg-sos-fg/15 px-2 text-xs font-medium hover:bg-sos-fg/25 focus:outline-none focus-visible:ring-2 focus-visible:ring-sos-fg'

// Latest arrival first: an SOS synced late has an old `fired_at` but must not land behind "+N".
const byArrival = (a: SosAlert, b: SosAlert) => b.received_at.localeCompare(a.received_at)

/**
 * Keeps alerts that arrive after the first load in view: the list goes back to the
 * top, and opens when more arrived at once than the collapsed rows hold.
 */
function useShowArrivals(data: SosAlert[] | undefined, expand: () => void) {
  const list = useRef<HTMLUListElement>(null)
  const known = useRef<Set<string>>(undefined)
  useEffect(() => {
    if (!data) return
    const before = known.current
    known.current = new Set(data.map((a) => a.id))
    if (!before) return
    const rows = [...data].sort(byArrival)
    if (rows.every((a) => before.has(a.id))) return
    if (list.current) list.current.scrollTop = 0
    if (rows.slice(PHONE_ROWS).some((a) => !before.has(a.id))) expand()
  }, [data, expand])
  return list
}

/** Alarm side effects: beep until acknowledged or muted, flash the title, notify new alerts. */
function useAlarm(alerts: SosAlert[], muted: boolean, describe: (a: SosAlert) => { title: string; body: string }) {
  const count = alerts.length
  const seen = useRef<Set<string>>(new Set())
  const [announce, setAnnounce] = useState('')
  const describeRef = useRef(describe)
  describeRef.current = describe

  // Browsers only allow audio after a user gesture: unlock on the first one.
  useEffect(() => {
    const unlock = () => unlockAudio()
    window.addEventListener('pointerdown', unlock, { passive: true })
    window.addEventListener('keydown', unlock)
    return () => {
      window.removeEventListener('pointerdown', unlock)
      window.removeEventListener('keydown', unlock)
    }
  }, [])

  useEffect(() => {
    if (count === 0 || muted) return
    beep()
    const id = window.setInterval(beep, BEEP_EVERY_MS)
    return () => window.clearInterval(id)
  }, [count, muted])

  useEffect(() => {
    if (count === 0) return
    const base = document.title
    let on = false
    const id = window.setInterval(() => {
      on = !on
      document.title = on ? flashTitle(count, base) : base
    }, FLASH_EVERY_MS)
    return () => {
      window.clearInterval(id)
      document.title = base
    }
  }, [count])

  // New alerts: announce once (text only) and raise a desktop notification.
  useEffect(() => {
    const fresh = alerts.filter((a) => !seen.current.has(a.id))
    seen.current = new Set(alerts.map((a) => a.id))
    if (fresh.length === 0) return
    setAnnounce(
      fresh
        .map((a) => describeRef.current(a))
        .map((d) => `${d.title}. ${d.body}`)
        .join('. ')
    )
    for (const a of fresh) {
      const d = describeRef.current(a)
      notify(d.title, d.body, `sos-${a.id}`)
    }
  }, [alerts])

  return announce
}

/**
 * Banner for unacknowledged SOS alerts of **all** sites the user can see
 * (WEB-3), polled every 10 s for admin / supervisor, with sound, title
 * flashing and optional desktop notifications. The live region only carries
 * text; the controls sit outside it.
 */
export function SosBanner() {
  const { can } = useAuth()
  const { sites } = useSite()
  const { t, lang } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const onError = useErrorToast()
  const { data } = useActiveSos()
  const [muted, setMutedState] = useState(() => readStored(STORAGE_KEYS.sosMuted) === '1')
  const [perm, setPerm] = useState(notificationPermission)
  const [expanded, setExpanded] = useState(false)
  const expand = useCallback(() => setExpanded(true), [])
  const list = useShowArrivals(data, expand)

  const alerts = can('viewSos') ? data ?? [] : []
  const siteOf = (a: SosAlert) => sites.find((s) => s.id === a.site_id)
  const multiSite = sites.length > 1
  const tzOf = (a: SosAlert) => siteOf(a)?.timezone ?? 'Asia/Jakarta'

  const describe = (a: SosAlert) => ({
    title: t('sos.notifyTitle', { site: siteOf(a)?.name ?? '—' }),
    body: t('sos.notifyBody', { guard: a.guard_name || '—', time: formatDateTime(a.fired_at, tzOf(a), lang) }),
  })
  const announce = useAlarm(alerts, muted, describe)
  const rows = [...alerts].sort(byArrival)

  const setMuted = (v: boolean) => {
    setMutedState(v)
    writeStored(STORAGE_KEYS.sosMuted, v ? '1' : null)
    if (!v) unlockAudio()
  }

  const ack = useMutation({
    mutationFn: (id: string) => apiClient.post(`/sos/${id}/acknowledge`),
    onSuccess: () => {
      toast.success(t('sos.ackDone'))
      qc.invalidateQueries({ queryKey: ['sos'] })
      qc.invalidateQueries({ queryKey: ['dashboard'] })
    },
    onError,
  })

  return (
    <div className="no-print">
      {/* Screen readers: text only, announced when a new alert arrives. */}
      <div role="alert" className="sr-only">
        {alerts.length > 0 ? announce : ''}
      </div>
      {alerts.length > 0 && (
        <section aria-label={t('sos.bannerTitle')} className="keep-light bg-sos text-sos-fg px-3 py-2 sm:px-6 sm:py-3">
          <div className="mx-auto flex max-w-[1400px] flex-col gap-1 lg:px-2">
            <div className="flex items-center gap-2.5 text-sm font-semibold">
              <span className="relative flex h-7 w-7 shrink-0 items-center justify-center rounded-full bg-sos-fg/15">
                <span className="absolute inline-flex h-full w-full animate-ping2 rounded-full bg-sos-fg/30" aria-hidden="true" />
                <Siren className="relative h-4 w-4" aria-hidden="true" />
              </span>
              <h2 className="min-w-0">
                <span className="sr-only sm:not-sr-only">{t('sos.bannerTitle')} · </span>
                {t('sos.bannerCount', { n: alerts.length })}
              </h2>
              <div className="ml-auto flex shrink-0 items-center gap-1.5">
                <button type="button" aria-pressed={muted} onClick={() => setMuted(!muted)} className={HEADER_BUTTON}>
                  {muted ? <VolumeX className="h-4 w-4" aria-hidden="true" /> : <Volume2 className="h-4 w-4" aria-hidden="true" />}
                  <span className="sr-only sm:not-sr-only">{muted ? t('sos.soundOff') : t('sos.soundOn')}</span>
                </button>
                {perm === 'default' && (
                  <button type="button" onClick={async () => setPerm(await requestNotifications())} className={HEADER_BUTTON}>
                    <Bell className="h-4 w-4" aria-hidden="true" />
                    <span className="sr-only sm:not-sr-only">{t('sos.notifyEnable')}</span>
                  </button>
                )}
                {perm === 'granted' && (
                  <span className="inline-flex items-center gap-1 text-xs font-medium">
                    <BellRing className="h-3.5 w-3.5" aria-hidden="true" />
                    <span className="sr-only sm:not-sr-only">{t('sos.notifyOn')}</span>
                  </span>
                )}
              </div>
            </div>
            <ul ref={list} className={expanded ? 'max-h-[50vh] overflow-y-auto' : undefined}>
              {rows.map((a, i) => (
                <li
                  key={a.id}
                  className={`flex items-center gap-2 border-t border-sos-fg/25 py-1.5 text-sm ${
                    expanded || i < PHONE_ROWS ? '' : i < DESKTOP_ROWS ? 'max-sm:hidden' : 'hidden'
                  }`}
                >
                  <div className="flex min-w-0 flex-1 flex-col leading-snug sm:flex-row sm:flex-wrap sm:items-center sm:gap-x-4">
                    <span className="break-words font-semibold">{t('sos.firedBy', { guard: a.guard_name || '—' })}</span>
                    <span className="flex flex-wrap gap-x-2 text-xs sm:gap-x-4 sm:text-sm">
                      {multiSite && <span className="font-medium">{siteOf(a)?.name ?? '—'}</span>}
                      <span className="whitespace-nowrap">{formatDateTime(a.fired_at, tzOf(a), lang)}</span>
                      {(a.gps_lat == null || a.gps_lng == null) && <span className="whitespace-nowrap">{t('sos.noGps')}</span>}
                    </span>
                  </div>
                  {a.gps_lat != null && a.gps_lng != null && (
                    <a
                      href={mapsUrl(a.gps_lat, a.gps_lng)}
                      target="_blank"
                      rel="noreferrer"
                      className="inline-flex h-8 min-w-8 shrink-0 items-center justify-center gap-1 underline decoration-sos-fg/60 underline-offset-2 focus:outline-none focus-visible:ring-2 focus-visible:ring-sos-fg"
                    >
                      <MapPin className="h-4 w-4" aria-hidden="true" />
                      <span className="sr-only sm:not-sr-only">{t('common.openMap')}</span>
                    </a>
                  )}
                  <Button
                    size="sm"
                    variant="secondary"
                    className="shrink-0 !bg-sos-fg !text-sos !ring-sos-fg"
                    loading={ack.isPending && ack.variables === a.id}
                    onClick={() => ack.mutate(a.id)}
                    aria-label={`${t('sos.acknowledge')} — ${a.guard_name || '—'}${multiSite ? `, ${siteOf(a)?.name ?? ''}` : ''}`}
                  >
                    {t('sos.acknowledge')}
                  </Button>
                </li>
              ))}
            </ul>
            {alerts.length > PHONE_ROWS && (
              <button
                type="button"
                aria-expanded={expanded}
                onClick={() => setExpanded(!expanded)}
                className={`${HEADER_BUTTON} w-full ${alerts.length > DESKTOP_ROWS ? '' : 'sm:hidden'}`}
              >
                {expanded ? (
                  t('sos.showLess')
                ) : (
                  <>
                    <span className="sm:hidden">{t('sos.more', { n: alerts.length - PHONE_ROWS })}</span>
                    <span className="hidden sm:inline">{t('sos.more', { n: alerts.length - DESKTOP_ROWS })}</span>
                  </>
                )}
              </button>
            )}
          </div>
        </section>
      )}
    </div>
  )
}
