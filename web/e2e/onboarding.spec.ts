import type { Page } from '@playwright/test'
import { expect, openAs, quiet, seriousA11yViolations, settle, test } from './fixtures'

/** The page must not scroll sideways on a small phone. */
async function fits(page: Page) {
  await quiet(page)
  expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0)
}

// TAQ-36: the whole wizard at 360 px. The test patrol needs a tablet, which the demo has not got.
test.describe('guided setup (demo) @mobile', () => {
  test.use({ viewport: { width: 360, height: 740 } })

  test('client, location, route, guard, tablet and QR codes, and it resumes after a reload', async ({ page, problems }) => {
    await page.addInitScript(() => {
      window.print = () => window.dispatchEvent(new Event('afterprint'))
    })
    await openAs(page, 'admin', '/setup')
    await page.getByRole('link', { name: 'Mulai pengaturan terpandu' }).click()
    await settle(page)
    await page.getByRole('button', { name: /Lokasi/ }).click()
    await page.getByRole('button', { name: 'Siapkan lokasi baru' }).click()

    await page.getByLabel('Nama perusahaan klien baru').fill('PT Maju Bersama')
    await fits(page)
    expect(await seriousA11yViolations(page)).toEqual([])
    await page.getByRole('button', { name: 'Buat klien' }).click()

    await page.getByRole('button', { name: 'Buat lokasi' }).click()
    const site = page.getByRole('dialog')
    await site.getByLabel(/Nama lokasi/).fill('Pos Uji')
    await site.getByRole('button', { name: 'Simpan' }).click()
    // The new location is selected at once, not the previous one.
    await expect(page.getByRole('button', { name: /Rute patroli/ })).toHaveAttribute('aria-expanded', 'true')

    await page.getByRole('button', { name: 'Buat rute' }).click()
    const route = page.getByRole('dialog')
    await route.getByLabel(/Nama rute/).fill('Rute Uji')
    await route.getByRole('button', { name: /Tambah checkpoint|Tambah titik/ }).click()
    await route.getByLabel(/Nama (checkpoint|titik) 1/).fill('Gerbang')
    await route.getByRole('button', { name: 'Buat rute' }).click()

    await page.getByRole('button', { name: 'Tambah satpam' }).click()
    const guard = page.getByRole('dialog')
    await guard.getByLabel(/Nama lengkap/).fill('Budi Uji')
    await guard.getByRole('button', { name: 'Tambah satpam' }).click()
    const pin = page.getByRole('dialog')
    await pin.getByLabel(/^PIN/).first().fill('4821')
    await pin.getByLabel(/Ulangi|Konfirmasi/).fill('4821')
    await pin.getByRole('button', { name: 'Simpan PIN' }).click()

    await expect(page.getByRole('button', { name: /Tablet pos jaga/ })).toHaveAttribute('aria-expanded', 'true')
    await fits(page)
    expect(await seriousA11yViolations(page)).toEqual([])

    // Progress is kept: a reload resumes at the same step.
    await page.reload()
    await settle(page)
    await expect(page.getByRole('button', { name: /Tablet pos jaga/ })).toHaveAttribute('aria-expanded', 'true')
    await page.getByRole('button', { name: 'Setujui — Tablet Pos Belakang' }).click()
    // The tablet step stays open (a password may be on screen); the user moves on.
    await page.getByRole('button', { name: 'Lanjutkan' }).click()

    await page.getByRole('button', { name: 'Kode QR — Rute Uji' }).click()
    await fits(page)
    await page.getByRole('dialog').getByRole('button', { name: 'Cetak' }).click()
    await page.getByRole('dialog').getByRole('button', { name: 'Tutup' }).first().click()

    await expect(page.getByText('Menunggu patroli dari tablet.')).toBeVisible()
    await fits(page)
    expect(problems).toEqual([])
  })

  test('an empty installation starts the wizard, at the client company', async ({ page, problems }) => {
    await openAs(page, 'admin', '/')
    await page.getByRole('button', { name: 'Mulai dari kosong' }).click()
    await page.getByRole('button', { name: 'Mulai pengaturan terpandu' }).click()
    await expect(page.getByRole('button', { name: /Perusahaan klien/ })).toHaveAttribute('aria-expanded', 'true')
    await fits(page)
    expect(problems).toEqual([])
  })
})
