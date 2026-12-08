import { Bar, BarChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'
import { useT } from '../../i18n/context'

export interface WeeklyPoint {
  label: string
  present: number
  late: number
  absent: number
}

/** Token colour as an rgb() string (recharts needs real colours, not var()). Follows light/dark. */
function token(name: string, fallback: string): string {
  if (typeof document === 'undefined') return fallback
  const v = getComputedStyle(document.documentElement).getPropertyValue(`--${name}`).trim()
  return v ? `rgb(${v.split(/\s+/).join(' ')})` : fallback
}

/** Corner radius from the theme's radius var (0 on Graphite pages, D-106), in px. */
function radius(name: string, fallback: number): number {
  if (typeof document === 'undefined') return fallback
  const v = parseFloat(getComputedStyle(document.documentElement).getPropertyValue(`--${name}`))
  return Number.isNaN(v) ? fallback : v
}

/**
 * Stacked weekly attendance bars (TAQ-49): present in ink, late in neutral, absent in the
 * one status colour (danger). Colours come from --action, --border-strong and --danger.
 * Loaded lazily (WEB-9) so recharts is not part of the landing page's first paint.
 */
export default function WeeklyChart({ data }: { data: WeeklyPoint[] }) {
  const t = useT()
  const ink = token('action', '#1b2a4a')
  const late = token('border-strong', '#8f8a7c')
  const absent = token('danger', '#a4191f')
  const muted = token('muted', '#5b6068')
  const grid = token('border', '#ddd8cc')
  const r = radius('r-sm', 4)
  return (
    <ResponsiveContainer width="100%" height="100%">
      <BarChart data={data} margin={{ top: 4, right: 0, left: -28, bottom: 0 }} barCategoryGap="28%">
        <CartesianGrid vertical={false} stroke={grid} />
        <XAxis dataKey="label" tickLine={false} axisLine={false} tick={{ fontSize: 11, fill: muted }} />
        <YAxis allowDecimals={false} tickLine={false} axisLine={false} tick={{ fontSize: 11, fill: muted }} />
        <Tooltip cursor={{ fill: grid, opacity: 0.4 }} contentStyle={{ borderRadius: radius('r-md', 10), border: `1px solid ${grid}`, fontSize: 12 }} />
        <Bar dataKey="present" name={t('status.present')} stackId="a" fill={ink} />
        <Bar dataKey="late" name={t('status.late')} stackId="a" fill={late} />
        <Bar dataKey="absent" name={t('status.absent')} stackId="a" fill={absent} radius={[r, r, 0, 0]} />
      </BarChart>
    </ResponsiveContainer>
  )
}
