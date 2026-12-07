// Chain check in the Evidence block (D-086): incident, scan and attendance drawers,
// light and dark at 360px, with an axe scan of each. Demo data: shows the UI only.
import { createRequire } from 'node:module'

const AxeBuilder = createRequire(new URL('../../../../web/package.json', import.meta.url))('@axe-core/playwright').default

export default async function ({ page, expect, openAs, shot, note, quiet }) {
  await page.setViewportSize({ width: 360, height: 800 })
  const axe = async (what) => {
    await quiet()
    const r = await new AxeBuilder({ page }).include('[role="dialog"]').withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']).analyze()
    const bad = r.violations.filter((v) => v.impact === 'serious' || v.impact === 'critical')
    note(`axe ${what}: ${bad.length} serious/critical${bad.length ? ' ' + bad.map((v) => v.id).join(',') : ''}`)
    expect(bad.length).toBe(0)
  }
  const check = async (what) => {
    const dialog = page.getByRole('dialog')
    const state = dialog.getByText(/(Cocok|TIDAK cocok) dengan rantai|Tidak diperiksa|Tidak ada entri rantai/).first()
    await expect(state).toBeVisible()
    await state.scrollIntoViewIfNeeded()
    note(`${what}: ${await state.textContent()}`)
    await expect(dialog.getByText(/Untuk bukti independen/)).toBeVisible()
    expect(await dialog.textContent()).not.toContain('Terverifikasi')
    const width = await dialog.evaluate((d) => [...d.querySelectorAll('*')].reduce((m, e) => Math.max(m, e.getBoundingClientRect().right), 0))
    note(`${what}: widest element ends at ${Math.round(width)}px of 360`)
    await shot(what)
    await axe(what)
  }
  for (const theme of ['light', 'dark']) {
    await openAs('admin', '/incidents')
    await page.evaluate((t) => localStorage.setItem('sp.theme', t), theme)
    await openAs('admin', '/incidents')
    await page.locator('main [role="button"], main tbody tr, main li button').first().click()
    await check(`incident ${theme}`)
    await openAs('admin', '/patrol?tab=history')
    await page.locator('main tbody tr button, main tbody tr, main li button').first().click()
    await page.getByRole('dialog').getByRole('button', { name: /^Bukti untuk / }).first().click()
    await check(`scan ${theme}`)
    const yesterday = new Date(Date.now() + 7 * 3600_000 - 86_400_000).toISOString().slice(0, 10)
    await openAs('admin', `/attendance?date=${yesterday}`)
    await page.getByRole('button', { name: /^Riwayat — / }).first().click()
    await check(`attendance ${theme}`)
  }
}
