import type { ReactNode } from 'react'
import { useI18n, translateMaybe } from '../../i18n/context'
import { severityTone, statusTone, type Tone } from './styles'

export type { Tone }


const tones: Record<Tone, string> = {
  gray: 'bg-gray-100 text-gray-700 ring-gray-200',
  green: 'bg-ok-bg text-ok ring-ok/25',
  yellow: 'bg-warn-bg text-warn ring-warn/25',
  red: 'bg-danger-bg text-danger ring-danger/25',
  blue: 'bg-gray-100 text-gray-900 ring-gray-300',
  orange: 'bg-overdue-bg text-overdue ring-overdue/25',
  purple: 'bg-gray-100 text-gray-900 ring-gray-300',
}

const dots: Record<Tone, string> = {
  gray: 'bg-gray-400',
  green: 'bg-ok',
  yellow: 'bg-warn',
  red: 'bg-danger',
  blue: 'bg-gray-900',
  orange: 'bg-overdue',
  purple: 'bg-gray-500',
}

/** Small coloured status dot (optionally pulsing for "live" states). */
export function Dot({ tone = 'gray', pulse = false }: { tone?: Tone; pulse?: boolean }) {
  return (
    <span className="relative inline-flex h-2 w-2 shrink-0">
      {pulse && <span className={`absolute inline-flex h-full w-full animate-ping2 rounded-full ${dots[tone]} opacity-60`} />}
      <span className={`relative inline-flex h-2 w-2 rounded-full ${dots[tone]}`} />
    </span>
  )
}

export function Badge({ tone = 'gray', children, dot = false }: { tone?: Tone; children: ReactNode; dot?: boolean }) {
  return (
    <span
      className={`inline-flex items-center gap-1.5 whitespace-nowrap rounded-md px-2 py-0.5 text-xs font-medium ring-1 ring-inset ${tones[tone]}`}
    >
      {dot && <Dot tone={tone} />}
      {children}
    </span>
  )
}

/** Coloured, translated badge for any status value. */
export function StatusBadge({ status }: { status: string }) {
  const { lang } = useI18n()
  return (
    <Badge tone={statusTone[status] ?? 'gray'} dot>
      {translateMaybe(lang, `status.${status}`, status)}
    </Badge>
  )
}

export function SeverityBadge({ severity }: { severity: string }) {
  const { lang } = useI18n()
  return <Badge tone={severityTone[severity] ?? 'gray'} dot>{translateMaybe(lang, `severity.${severity}`, severity)}</Badge>
}
