// TAQ-28: the scorecard shows no verdict until targets are set; an admin sets
// them and the result is marked. A client user sees it without the button.
export default async function ({ page, expect, openAs, goto, shot, note, settle }) {
  await openAs('admin', '/reports?tab=scorecard')
  await page.getByRole('button', { name: 'Bulan ini' }).click()
  await settle()
  const attendance = page.getByRole('row', { name: /^Kehadiran/ }).first()
  await expect(attendance).toContainText('%')
  await expect(page.getByText('Belum ada target untuk klien ini')).toBeVisible()
  await shot('scorecard without targets')

  await page.getByRole('button', { name: 'Atur target' }).click()
  await page.getByLabel('Kehadiran, minimal (%)').fill('100')
  await page.getByLabel('Waktu respons SOS, maksimal (menit)').fill('5')
  await shot('targets form')
  await page.getByRole('button', { name: 'Simpan' }).click()
  await expect(attendance).toContainText('≥ 100,0%')
  await expect(attendance).toContainText(/Tercapai|Belum tercapai/)
  note(`attendance row: ${await attendance.innerText()}`)
  // The demo has open alerts this month, so a fast median is still not a met target.
  const sos = page.getByRole('row', { name: /^Waktu respons SOS/ }).first()
  await expect(sos).toContainText('Belum tercapai')
  await expect(sos).toContainText('belum ditanggapi')
  await sos.scrollIntoViewIfNeeded()
  note(`SOS row: ${await sos.innerText()}`)
  await shot('scorecard with targets')

  await openAs('client-readonly', '/reports?tab=scorecard')
  await expect(page.getByRole('row', { name: /^Kehadiran/ }).first()).toBeVisible()
  await expect(page.getByRole('button', { name: 'Atur target' })).toHaveCount(0)
  await shot('client view')

  await openAs('admin', '/reports?tab=scorecard', 'en')
  await expect(page.getByRole('row', { name: /^Attendance/ }).first()).toBeVisible()
  await goto('/reports')
  await expect(page.getByRole('heading', { name: 'Service scorecard' })).toBeVisible()
}
