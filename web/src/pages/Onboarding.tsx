import { useEffect, useState, type FormEvent, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, ChevronDown, KeyRound, ListChecks, Plus, Printer } from 'lucide-react'
import apiClient, { apiErrorCode, apiGet } from '../api/client'
import { TableSkeleton } from '../components/LoadingSkeleton'
import { Button } from '../components/ui/Button'
import { Field, FormError, Input, Select } from '../components/ui/Form'
import { ErrorState, Notice, PageHeader } from '../components/ui/States'
import { buttonClass } from '../components/ui/styles'
import { useSite } from '../context/site'
import { useAuth } from '../hooks/useAuth'
import { useI18n, type Key } from '../i18n/context'
import { errorText } from '../i18n/errors'
import { newSiteState, onboardingSteps, readSaved, usableRoutes, writeSaved, type SavedOnboarding, type StepKey } from '../lib/onboarding'
import { addDays, todayIn } from '../lib/time'
import { GuardModal } from './guards/GuardModal'
import { PinModal } from './guards/PinModal'
import { QrSheet } from './patrol/QrSheet'
import { RouteEditor } from './patrol/RouteEditor'
import { DeviceAccounts } from './settings/DeviceAccounts'
import { PendingRow } from './settings/DevicesTab'
import { SiteModal } from './settings/SiteModal'
import type { Device, Guard, PatrolRoute, SessionSummary, Site } from '../types'

interface Client {
  id: string
  name: string
  home_realm?: string
  active: boolean
}

/** The tablet and the test patrol happen elsewhere, so look again often. */
const POLL_MS = 5_000

/** Answers meaning this caller has no client step (docs/api.md, /clients). */
const NO_CLIENT_STEP = ['clients_disabled', 'vendor_admin_required']

const TITLE: Record<StepKey, Key> = {
  client: 'onb.client.title',
  site: 'onb.site.title',
  route: 'onb.route.title',
  guard: 'onb.guard.title',
  tablet: 'onb.tablet.title',
  qr: 'onb.qr.title',
  patrol: 'onb.patrol.title',
}

function Row({ children, action }: { children: ReactNode; action?: ReactNode }) {
  return (
    <li className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-gray-200 px-3.5 py-2.5">
      <span className="min-w-0 break-words text-sm text-gray-900">{children}</span>
      {action}
    </li>
  )
}

function ClientForm({ clients, onChoose, onNone }: { clients: Client[]; onChoose: (id: string) => void; onNone?: () => void }) {
  const { t, lang } = useI18n()
  const qc = useQueryClient()
  const [picked, setPicked] = useState('')
  const [name, setName] = useState('')
  // A client with its own realm cannot take a location created here (D-097).
  const choices = clients.filter((c) => c.active && !c.home_realm)
  const create = useMutation({
    mutationFn: () => apiClient.post<Client>('/clients', { name: name.trim() }).then((r) => r.data),
    onSuccess: (c) => {
      void qc.invalidateQueries({ queryKey: ['clients'] })
      onChoose(c.id)
    },
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (name.trim()) create.mutate()
  }
  return (
    <div className="space-y-4">
      {choices.length > 0 && (
        <div className="flex flex-wrap items-end gap-2">
          <Field label={t('onb.client.pick')} className="min-w-0 flex-1">
            <Select value={picked} onChange={(e) => setPicked(e.target.value)}>
              <option value="">—</option>
              {choices.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
            </Select>
          </Field>
          <Button variant="secondary" disabled={!picked} onClick={() => onChoose(picked)}>
            {t('onb.client.use')}
          </Button>
        </div>
      )}
      <form onSubmit={submit} noValidate className="space-y-2">
        <FormError message={create.error ? errorText(create.error, lang) : null} />
        <div className="flex flex-wrap items-end gap-2">
          <Field label={t('onb.client.name')} className="min-w-0 flex-1">
            <Input value={name} onChange={(e) => setName(e.target.value)} maxLength={100} autoComplete="off" />
          </Field>
          <Button type="submit" loading={create.isPending} disabled={!name.trim()}>
            {t('onb.client.create')}
          </Button>
        </div>
      </form>
      {onNone && (
        <Button variant="ghost" onClick={onNone}>
          {t('onb.client.none')}
        </Button>
      )}
    </div>
  )
}

export default function Onboarding() {
  const { t, lang } = useI18n()
  const { user } = useAuth()
  const qc = useQueryClient()
  const { sites, site: selected, setSiteId, isLoading: sitesLoading, error: sitesError, retry } = useSite()
  const [saved, setSaved] = useState<SavedOnboarding>(() => readSaved(user.realm))
  const save = (patch: Partial<SavedOnboarding>) =>
    setSaved((cur) => {
      const next = { ...cur, ...patch }
      writeSaved(user.realm, next)
      return next
    })
  const [picked, setPicked] = useState<StepKey | null>(null)
  const [modal, setModal] = useState<'site' | 'route' | 'guard' | null>(null)
  const [pinFor, setPinFor] = useState<{ guard: Guard; created: boolean } | null>(null)
  const [sheet, setSheet] = useState<PatrolRoute | null>(null)

  const flag = saved.newSite && newSiteState(saved.newSite, selected?.id ?? '', sites.map((s) => s.id))
  const stale = !sitesLoading && sites.length > 0 && !!flag && !flag.holds
  const appeared = flag?.appeared
  useEffect(() => {
    if (!stale) return
    if (appeared) setSiteId(appeared)
    setSaved((cur) => {
      const next = { ...cur, newSite: undefined, client: undefined }
      writeSaved(user.realm, next)
      return next
    })
  }, [stale, appeared, setSiteId, user.realm])
  const site = flag?.holds ? null : selected

  // The list may be old (another admin, a lost response): look before creating.
  const createSite = async () => {
    await qc.refetchQueries({ queryKey: ['sites'] })
    const now = qc.getQueryData<Site[]>(['sites']) ?? []
    if (now.every((s) => sites.some((x) => x.id === s.id))) setModal('site')
  }
  const assign = useMutation({
    mutationFn: (clientId: string) => apiClient.put<Site>(`/sites/${selected!.id}/client`, { client_org_id: clientId }).then((r) => r.data),
    onSuccess: (updated) => {
      qc.setQueryData<Site[]>(['sites'], (list) => list?.map((s) => (s.id === updated.id ? updated : s)))
      return qc.invalidateQueries({ queryKey: ['sites'] })
    },
  })
  const siteId = site?.id ?? ''
  const on = { enabled: !!site }

  const clientsQ = useQuery({ queryKey: ['clients'], queryFn: () => apiGet<Client[]>('/clients'), retry: false })
  const routesQ = useQuery({ queryKey: ['patrol-routes', siteId], queryFn: () => apiGet<PatrolRoute[]>('/patrol/routes', { site_id: siteId }), ...on })
  const guardsQ = useQuery({ queryKey: ['guards', siteId], queryFn: () => apiGet<Guard[]>('/guards', { site_id: siteId }), ...on })
  const devicesQ = useQuery({ queryKey: ['devices'], queryFn: () => apiGet<Device[]>('/devices'), refetchInterval: POLL_MS, ...on })
  const sessionsQ = useQuery({
    queryKey: ['patrol-sessions', siteId, 'onboarding'],
    queryFn: () => {
      const to = todayIn(site!.timezone)
      // The API serves at most 62 days; a test patrol is recent.
      return apiGet<SessionSummary[]>('/patrol/sessions', { site_id: siteId, from: addDays(to, -60), to })
    },
    refetchInterval: POLL_MS,
    ...on,
  })

  const queries = [routesQ, guardsQ, devicesQ, sessionsQ]
  if (sitesError && !selected) return <ErrorState error={sitesError} onRetry={retry} />
  if (sitesLoading || clientsQ.isLoading || (site && queries.some((q) => q.isLoading))) return <TableSkeleton />
  // Only a first load that failed blocks the page: a failed poll keeps the data.
  const failed = site ? queries.find((q) => q.error && !q.data) : undefined
  if (failed) return <ErrorState error={failed.error} onRetry={() => void failed.refetch()} />

  const clients = clientsQ.data ?? []
  const routes = (site && routesQ.data) || []
  const guards = ((site && guardsQ.data) || []).filter((g) => g.status === 'active')
  const devices = (site && devicesQ.data) || []
  const sessions = (site && sessionsQ.data) || []
  const hasClientStep = !NO_CLIENT_STEP.includes(apiErrorCode(clientsQ.error) ?? '')
  const steps = onboardingSteps({
    clients: hasClientStep,
    clientDecided: saved.client !== undefined,
    site,
    routes,
    guards,
    devices,
    sessions,
    printed: saved.printed,
  })
  const done = steps.filter((s) => s.done).length
  const next = steps.find((s) => !s.done)
  const open = picked ?? next?.key ?? 'patrol'
  // The one-time tablet password lives inside this step: do not move on by itself.
  if (open === 'tablet' && picked !== 'tablet') setPicked('tablet')
  const clientName = (id?: string | null) => clients.find((c) => c.id === id)?.name ?? '—'
  const ready = usableRoutes(routes)

  const body: Record<StepKey, () => ReactNode> = {
    client: () => {
      if (site?.client_org_id) return <p className="text-sm text-gray-900">{t('onb.client.of', { site: site.name, name: clientName(site.client_org_id) })}</p>
      if (site)
        return (
          <div className="space-y-3">
            <p className="text-sm text-gray-900">{t('onb.client.ofNone', { site: site.name })}</p>
            {!clientsQ.error && (
              <>
                <Notice tone="warn">{t('onb.client.assignHint')}</Notice>
                <FormError message={assign.error ? errorText(assign.error, lang) : null} />
                <ClientForm clients={clients} onChoose={(id) => assign.mutate(id)} />
              </>
            )}
          </div>
        )
      if (clientsQ.error)
        return (
          <div className="space-y-3">
            <ErrorState error={clientsQ.error} onRetry={() => void clientsQ.refetch()} />
            <Button variant="ghost" onClick={() => save({ client: null })}>
              {t('onb.client.none')}
            </Button>
          </div>
        )
      if (saved.client !== undefined)
        return (
          <div className="flex flex-wrap items-center gap-3">
            <p className="text-sm text-gray-900">{saved.client ? t('onb.client.chosen', { name: clientName(saved.client) }) : t('onb.client.chosenNone')}</p>
            <Button variant="secondary" size="sm" onClick={() => save({ client: undefined })}>
              {t('onb.client.change')}
            </Button>
          </div>
        )
      return (
        <ClientForm
          clients={clients}
          onChoose={(client) => {
            save({ client })
            setPicked(null)
          }}
          onNone={() => {
            save({ client: null })
            setPicked(null)
          }}
        />
      )
    },
    site: () =>
      site ? (
        <div className="flex flex-wrap items-center gap-3">
          <p className="text-sm text-gray-900">{t('onb.site.current', { site: site.name })}</p>
          <Button
            variant="secondary"
            size="sm"
            onClick={() => {
              save({ newSite: { from: site.id, known: sites.map((s) => s.id) }, client: undefined })
              setPicked(null)
            }}
          >
            {t('onb.site.another')}
          </Button>
        </div>
      ) : (
        <div className="flex flex-wrap gap-2">
          <Button onClick={() => void createSite()}>
            <Plus className="h-4 w-4" aria-hidden="true" />
            {t('onb.site.create')}
          </Button>
          {flag?.holds && selected && (
            <Button variant="ghost" onClick={() => save({ newSite: undefined, client: undefined })}>
              {t('onb.site.cancel', { site: selected.name })}
            </Button>
          )}
        </div>
      ),
    route: () => (
      <div className="space-y-3">
        <ul className="space-y-2">
          {ready.map((r) => (
            <Row key={r.id}>{t('onb.route.row', { name: r.name, n: r.checkpoints.length })}</Row>
          ))}
        </ul>
        <Button variant={ready.length ? 'secondary' : 'primary'} onClick={() => setModal('route')}>
          <Plus className="h-4 w-4" aria-hidden="true" />
          {t('onb.route.create')}
        </Button>
      </div>
    ),
    guard: () => (
      <div className="space-y-3">
        <ul className="space-y-2">
          {guards.map((g) => (
            <Row
              key={g.id}
              action={
                !g.has_pin && (
                  <Button size="sm" variant="secondary" onClick={() => setPinFor({ guard: g, created: false })}>
                    <KeyRound className="h-3.5 w-3.5" aria-hidden="true" />
                    {t('onb.guard.setPin')}
                  </Button>
                )
              }
            >
              {t(g.has_pin ? 'onb.guard.ready' : 'onb.guard.noPin', { name: g.name })}
            </Row>
          ))}
        </ul>
        <Button variant={guards.length ? 'secondary' : 'primary'} onClick={() => setModal('guard')}>
          <Plus className="h-4 w-4" aria-hidden="true" />
          {t('onb.guard.add')}
        </Button>
      </div>
    ),
    tablet: () => {
      const pending = devices.filter((d) => d.status === 'pending')
      const here = devices.filter((d) => d.status === 'active' && d.site_id === siteId)
      return (
        <div className="space-y-4">
          {here.length > 0 && <Notice>{t('onb.tablet.ready', { names: here.map((d) => d.name).join(', ') })}</Notice>}
          {pending.length > 0 ? (
            <ul className="divide-y divide-gray-100 rounded-xl border border-amber-200">
              {pending.map((d) => (
                <PendingRow key={d.id} device={d} />
              ))}
            </ul>
          ) : (
            here.length === 0 && (
              <p role="status" className="text-sm text-gray-600">
                {t('onb.tablet.waiting')}
              </p>
            )
          )}
          <DeviceAccounts />
        </div>
      )
    },
    qr: () => (
      <div className="flex flex-wrap gap-2">
        {ready.map((r) => (
          <Button key={r.id} onClick={() => setSheet(r)}>
            <Printer className="h-4 w-4" aria-hidden="true" />
            {t('onb.qr.open', { name: r.name })}
          </Button>
        ))}
      </div>
    ),
    patrol: () => {
      const mine = sessions.filter((s) => ready.some((r) => r.id === s.route_id))
      const finished = mine.find((s) => s.status === 'completed' && s.scanned_count > 0)
      const running = mine.find((s) => s.status === 'in_progress')
      return (
        <p role="status" className="text-sm font-medium text-gray-900">
          {finished
            ? t('onb.patrol.done', { guard: finished.guard_name, route: finished.route_name, a: finished.scanned_count, n: finished.total_checkpoints })
            : running
              ? t('onb.patrol.running', { a: running.scanned_count, n: running.total_checkpoints })
              : t(mine.length ? 'onb.patrol.unfinished' : 'onb.patrol.waiting')}
        </p>
      )
    },
  }

  const hint: Record<StepKey, Key> = {
    client: 'onb.client.body',
    site: 'onb.site.body',
    route: 'onb.route.body',
    guard: 'onb.guard.body',
    tablet: 'onb.tablet.body',
    qr: 'onb.qr.body',
    patrol: 'onb.patrol.body',
  }

  return (
    <div className="mx-auto max-w-3xl">
      <PageHeader icon={ListChecks} title={t('onb.title')} subtitle={t('onb.subtitle')} />
      {!hasClientStep && (
        <Notice>{t(apiErrorCode(clientsQ.error) === 'clients_disabled' ? 'onb.client.disabled' : 'onb.client.forbidden')}</Notice>
      )}
      {!next ? (
        <Notice>
          <strong>{t('onb.complete')}</strong> {t('onb.completeHint')}
        </Notice>
      ) : (
        <p className="mb-3 text-sm font-medium text-gray-700">{t('onb.progress', { done, total: steps.length })}</p>
      )}

      <ol className="space-y-3">
        {steps.map((s, i) => {
          const expanded = open === s.key
          const blocked = !site && s.key !== 'client' && s.key !== 'site'
          return (
            <li key={s.key} className={`rounded-2xl border bg-surface ${expanded ? 'border-primary-200 shadow-raised' : 'border-gray-200/80'}`}>
              <h2>
                <button
                  type="button"
                  aria-expanded={expanded}
                  onClick={() => setPicked(s.key)}
                  className="flex w-full items-center gap-3 rounded-2xl p-4 text-left focus:outline-none focus-visible:ring-2 focus-visible:ring-primary-500"
                >
                  <span
                    className={`flex h-7 w-7 shrink-0 items-center justify-center rounded-full text-xs font-semibold tabular-nums ${
                      s.done ? 'bg-emerald-50 text-emerald-700' : 'bg-gray-100 text-gray-600'
                    }`}
                  >
                    {s.done ? <Check className="h-4 w-4" aria-hidden="true" /> : i + 1}
                  </span>
                  <span className="min-w-0 flex-1 text-[15px] font-semibold text-gray-900">
                    {t(TITLE[s.key])}
                    {s.done && <span className="sr-only"> ({t('setup.done')})</span>}
                  </span>
                  <ChevronDown className={`h-4 w-4 shrink-0 text-gray-500 ${expanded ? 'rotate-180' : ''}`} aria-hidden="true" />
                </button>
              </h2>
              {expanded && (
                <div className="space-y-4 px-4 pb-4">
                  <p className="text-sm leading-relaxed text-gray-600">{t(hint[s.key])}</p>
                  {blocked ? <p className="text-sm text-gray-900">{t('onb.needSite')}</p> : body[s.key]()}
                  {/* A finished step the user went back to leads on to the open one. */}
                  {s.done && next && picked && (
                    <Button variant="soft" onClick={() => setPicked(null)}>
                      {t('onb.next')}
                    </Button>
                  )}
                </div>
              )}
            </li>
          )
        })}
      </ol>

      <Link to="/setup" className={buttonClass('ghost', 'md', 'mt-4')}>
        {t('onb.checklist')}
      </Link>

      {modal === 'site' && (
        <SiteModal
          site={null}
          clientOrgId={(hasClientStep && saved.client) || undefined}
          onClose={() => setModal(null)}
          onSaved={(s) => {
            // Select the new location now: until the list reloads, the old one would show.
            qc.setQueryData<Site[]>(['sites'], (list = []) => (list.some((x) => x.id === s.id) ? list : [...list, s]))
            save({ newSite: undefined, client: undefined })
            setPicked(null)
          }}
        />
      )}
      {modal === 'route' && site && <RouteEditor site={site} route={null} onClose={() => setModal(null)} />}
      {modal === 'guard' && (
        <GuardModal guard={null} defaultSiteId={siteId} onClose={() => setModal(null)} onSaved={(guard) => setPinFor({ guard, created: true })} />
      )}
      {pinFor && <PinModal guard={pinFor.guard} justCreated={pinFor.created} onClose={() => setPinFor(null)} />}
      {sheet && <QrSheet route={sheet} onClose={() => setSheet(null)} onPrint={() => save({ printed: [...new Set([...saved.printed, sheet.id])] })} />}
    </div>
  )
}
