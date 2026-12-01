import type { LucideIcon } from 'lucide-react'

// Tone only picks the ink shade; there is no tint, tile or ring (TAQ-45).
export type TintTone = 'blue' | 'green' | 'amber' | 'red' | 'orange' | 'teal' | 'gray'

/** Plain 1.5-stroke icon in ink (muted for gray). */
export function IconTile({
  icon: Icon,
  tone = 'blue',
  size = 'md',
}: {
  icon: LucideIcon
  tone?: TintTone
  size?: 'sm' | 'md' | 'lg'
}) {
  const ico = size === 'lg' ? 'h-6 w-6' : size === 'sm' ? 'h-4 w-4' : 'h-5 w-5'
  return (
    <span className={`flex shrink-0 items-center justify-center ${tone === 'gray' ? 'text-gray-500' : 'text-gray-800'}`}>
      <Icon className={ico} strokeWidth={1.5} aria-hidden="true" />
    </span>
  )
}
