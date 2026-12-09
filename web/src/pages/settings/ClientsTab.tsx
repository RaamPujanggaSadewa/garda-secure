import { useState, type FormEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Building2, Pencil, Plus, Power, PowerOff } from 'lucide-react'
import apiClient, { apiErrorCode, apiGet } from '../../api/client'
import { TableSkeleton } from '../../components/LoadingSkeleton'
import { Badge } from '../../components/ui/Badge'
import { Button } from '../../components/ui/Button'
import { Field, FormError, Input, Select } from '../../components/ui/Form'
import { Modal } from '../../components/ui/Modal'
import { EmptyState, ErrorState, Notice } from '../../components/ui/States'
import { useErrorToast, useToast } from '../../components/toast/context'
import { useI18n } from '../../i18n/context'
import { errorText } from '../../i18n/errors'
import { config } from '../../config'
import { ConfirmDialog, IconTile, SectionHeader } from './kit'
import type { ClientOrg } from '../../types'

/** Payload of GET/POST/PUT /clients (name + home_realm; home_realm set only on create). */
interface ClientBody {
  name: string
  home_realm?: string | null
}

function ClientModal({ existing, onClose }: { existing: ClientOrg | null; onClose: () => void }) {
  const { t, lang } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const [name, setName] = useState(existing?.name ?? '')
  const [homeRealm, setHomeRealm] = useState('')
  const [err, setErr] = useState('')

  const save = useMutation({
    mutationFn: async (): Promise<ClientOrg> => {
      const body: ClientBody = { name: name.trim() }
      if (existing) {
        const res = await apiClient.put<ClientOrg>(`/clients/${existing.id}`, body)
        return res.data
      }
      body.home_realm = homeRealm.trim() || null
      const res = await apiClient.post<ClientOrg>('/clients', body)
      return res.data
    },
    onSuccess: () => {
      toast.success(existing ? t('common.saved') : t('adm.clt.created'))
      qc.invalidateQueries({ queryKey: ['clients'] })
      onClose()
    },
  })

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!name.trim()) return setErr(t('common.required'))
    setErr('')
    save.mutate()
  }

  return (
    <Modal
      open
      onClose={onClose}
      title={existing ? t('adm.clt.editTitle', { name: existing.name }) : t('adm.clt.newTitle')}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button type="submit" form="client-form" loading={save.isPending}>
            {existing ? t('common.save') : t('common.create')}
          </Button>
        </>
      }
    >
      <form id="client-form" onSubmit={submit} className="space-y-4" noValidate>
        <FormError message={err || (save.error ? errorText(save.error, lang) : null)} />
        <Field label={t('adm.clt.name')} required hint={t('adm.clt.nameHint')}>
          <Input value={name} onChange={(e) => setName(e.target.value)} maxLength={200} autoFocus />
        </Field>
        {!existing && (
          <Field label={t('adm.clt.homeRealm')} optional hint={t('adm.clt.homeRealmHint')}>
            <Select value={homeRealm} onChange={(e) => setHomeRealm(e.target.value)}>
              <option value="">{t('adm.clt.homeRealmNone')}</option>
              {config.realms.map((r) => (
                <option key={r.id} value={r.id}>
                  {r.label}
                </option>
              ))}
            </Select>
          </Field>
        )}
      </form>
    </Modal>
  )
}

export function ClientsTab() {
  const { t } = useI18n()
  const toast = useToast()
  const onError = useErrorToast()
  const qc = useQueryClient()
  const [adding, setAdding] = useState(false)
  const [editing, setEditing] = useState<ClientOrg | null>(null)
  const [toggling, setToggling] = useState<ClientOrg | null>(null)

  const { data, isLoading, error, refetch } = useQuery({
    queryKey: ['clients'],
    queryFn: () => apiGet<ClientOrg[]>('/clients'),
    retry: false,
  })

  const toggleActive = useMutation({
    mutationFn: (c: ClientOrg) =>
      apiClient.patch<ClientOrg>(`/clients/${c.id}/${c.active ? 'deactivate' : 'activate'}`),
    onSuccess: (_r, c) => {
      toast.success(c.active ? t('adm.clt.deactivated') : t('adm.clt.activated'))
      qc.invalidateQueries({ queryKey: ['clients'] })
      setToggling(null)
    },
    onError,
  })

  if (isLoading) return <TableSkeleton />
  if (error) {
    const code = apiErrorCode(error)
    if (code === 'clients_disabled') {
      return (
        <>
          <SectionHeader title={t('adm.clt.title')} description={t('adm.clt.intro')} />
          <Notice>{t('adm.clt.disabled')}</Notice>
        </>
      )
    }
    if (code === 'vendor_admin_required') {
      return (
        <>
          <SectionHeader title={t('adm.clt.title')} description={t('adm.clt.intro')} />
          <Notice>{t('adm.clt.forbidden')}</Notice>
        </>
      )
    }
    return <ErrorState error={error} onRetry={() => refetch()} />
  }

  const rows = (data ?? []).slice().sort((a, b) => a.name.localeCompare(b.name))

  return (
    <>
      <SectionHeader
        title={t('adm.clt.title')}
        description={t('adm.clt.intro')}
        actions={
          <Button onClick={() => setAdding(true)}>
            <Plus className="h-4 w-4" aria-hidden="true" />
            {t('adm.clt.new')}
          </Button>
        }
      />

      {rows.length === 0 ? (
        <EmptyState icon={Building2} title={t('adm.clt.emptyTitle')} message={t('adm.clt.empty')}>
          <Button onClick={() => setAdding(true)}>
            <Plus className="h-4 w-4" aria-hidden="true" />
            {t('adm.clt.new')}
          </Button>
        </EmptyState>
      ) : (
        <ul className="space-y-3">
          {rows.map((c) => (
            <li
              key={c.id}
              className={`flex flex-wrap items-center gap-3 rounded-2xl border px-4 py-3 shadow-card ${
                c.active ? 'border-gray-200/80 bg-surface' : 'border-gray-200 bg-gray-50/70'
              }`}
            >
              <IconTile icon={Building2} tone={c.active ? 'blue' : 'gray'} size="sm" />
              <div className="min-w-0 flex-1">
                <p className="flex flex-wrap items-center gap-2 text-sm font-semibold text-gray-900">
                  <span className="truncate">{c.name}</span>
                  {!c.active && <Badge tone="gray">{t('common.inactive')}</Badge>}
                </p>
                <p className="text-xs text-gray-500">
                  {c.home_realm ? t('adm.clt.ownRealm', { realm: c.home_realm }) : t('adm.clt.sharedRealm')}
                  {' · '}
                  {t('adm.clt.createdAt', { when: c.created_at.slice(0, 10) })}
                </p>
              </div>
              <div className="flex flex-wrap gap-2">
                <Button size="sm" variant="secondary" onClick={() => setEditing(c)} aria-label={`${t('common.edit')} — ${c.name}`}>
                  <Pencil className="h-3.5 w-3.5" aria-hidden="true" />
                  <span className="hidden sm:inline">{t('common.edit')}</span>
                </Button>
                <Button
                  size="sm"
                  variant="ghost"
                  className={c.active ? 'text-red-700 hover:bg-red-50 hover:text-red-800' : 'text-emerald-700 hover:bg-emerald-50 hover:text-emerald-800'}
                  onClick={() => setToggling(c)}
                  aria-label={`${c.active ? t('adm.clt.deactivate') : t('adm.clt.activate')} — ${c.name}`}
                >
                  {c.active ? <PowerOff className="h-3.5 w-3.5" aria-hidden="true" /> : <Power className="h-3.5 w-3.5" aria-hidden="true" />}
                  <span className="hidden sm:inline">{c.active ? t('adm.clt.deactivate') : t('adm.clt.activate')}</span>
                </Button>
              </div>
            </li>
          ))}
        </ul>
      )}

      {adding && <ClientModal existing={null} onClose={() => setAdding(false)} />}
      {editing && <ClientModal existing={editing} onClose={() => setEditing(null)} />}
      <ConfirmDialog
        open={!!toggling}
        title={
          toggling?.active
            ? t('adm.clt.deactivateTitle', { name: toggling?.name ?? '' })
            : t('adm.clt.activateTitle', { name: toggling?.name ?? '' })
        }
        message={toggling?.active ? t('adm.clt.deactivateBody') : t('adm.clt.activateBody')}
        confirmLabel={toggling?.active ? t('adm.clt.deactivate') : t('adm.clt.activate')}
        loading={toggleActive.isPending}
        onConfirm={() => toggling && toggleActive.mutate(toggling)}
        onClose={() => setToggling(null)}
      />
    </>
  )
}
