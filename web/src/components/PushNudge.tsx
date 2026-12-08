import { useState } from 'react'
import { Link } from 'react-router-dom'
import { BellRing } from 'lucide-react'
import { useAuth } from '../hooks/useAuth'
import { usePush } from '../hooks/usePush'
import { useI18n } from '../i18n/context'
import { readStored, STORAGE_KEYS, writeStored } from '../lib/storage'
import { ActionStrip } from './ui/ActionStrip'
import { buttonClass } from './ui/styles'

function Hint({ onDismiss }: { onDismiss: () => void }) {
  const { t } = useI18n()
  const push = usePush()
  // Only when it can actually be turned on here: supported, set up on the server, not blocked, not on yet.
  if (push.state !== 'off') return null
  // One compact line: the title says it all; the longer explanation lives on /notifications.
  return (
    <ActionStrip
      as="aside"
      icon={BellRing}
      iconClassName="text-danger"
      title={t('push.nudge.title')}
      dismiss={
        <button type="button" onClick={onDismiss} className={buttonClass('ghost', 'sm')}>
          {t('push.nudge.dismiss')}
        </button>
      }
      action={
        <Link to="/notifications" className={buttonClass('secondary', 'sm')}>
          {t('push.nudge.cta')}
        </Link>
      }
    />
  )
}

/**
 * One-time dashboard hint for admins and supervisors to turn on push for SOS
 * alerts on this browser; "Not now" hides it for good in this browser.
 */
export function PushNudge() {
  const { can } = useAuth()
  const [dismissed, setDismissed] = useState(() => readStored(STORAGE_KEYS.pushNudgeDismissed) === '1')
  if (!can('viewSos') || dismissed) return null
  return (
    <Hint
      onDismiss={() => {
        writeStored(STORAGE_KEYS.pushNudgeDismissed, '1')
        setDismissed(true)
      }}
    />
  )
}
