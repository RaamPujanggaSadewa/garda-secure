import type { ExportAuditRow } from '../types'

export type Level = 'ok' | 'info' | 'warn'

/**
 * How much to worry about the signing of an export that went out. Only "signed" is
 * fully good; a head signed a moment before ("reused") and a read of the kept copy
 * ("stored") are explained, not alarming; everything else (signer unreachable, refused,
 * not set up, not recorded) is a warning. A failed or too-large export has no file.
 */
export function signingLevel(row: Pick<ExportAuditRow, 'result' | 'signing'>): Level {
  if (row.result !== 'ok' || row.signing === 'signed') return 'ok'
  if (row.signing === 'reused' || row.signing === 'stored') return 'info'
  return 'warn'
}

