import { useId, type ReactNode } from 'react'
import type { LucideIcon } from 'lucide-react'

/**
 * One-line notice with its actions: icon, title, then the actions at the right.
 * The order of the actions is fixed here, not by each caller: a quiet "dismiss"
 * (Not now, Later) comes first and the main action is always the last one, at the
 * far right. Every strip on a page then lines its main buttons up in one column.
 */
export function ActionStrip({
  icon: Icon,
  iconClassName = 'text-gray-900',
  title,
  action,
  dismiss,
  as = 'div',
}: {
  icon: LucideIcon
  iconClassName?: string
  title: ReactNode
  /** The main action (usually a secondary-sized button or link). Always rendered last. */
  action: ReactNode
  /** Optional quiet action that closes the strip. Rendered before `action`. */
  dismiss?: ReactNode
  /** `aside` makes the strip a labelled complementary landmark. */
  as?: 'div' | 'aside'
}) {
  const id = useId()
  const Tag = as
  return (
    <Tag
      aria-labelledby={as === 'aside' ? id : undefined}
      className="mb-3 flex flex-col gap-3 rounded-xl border border-gray-200 bg-surface px-4 py-2.5 sm:flex-row sm:items-center"
    >
      <div className="flex min-w-0 flex-1 items-center gap-3">
        <Icon className={`h-4 w-4 shrink-0 ${iconClassName}`} strokeWidth={1.75} aria-hidden="true" />
        <p id={id} className="min-w-0 flex-1 break-words text-sm font-medium text-gray-900">
          {title}
        </p>
      </div>
      <div data-strip-actions="" className="flex flex-wrap items-center gap-1.5 sm:shrink-0">
        {dismiss}
        {action}
      </div>
    </Tag>
  )
}
