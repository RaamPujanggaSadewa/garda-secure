// TAQ-30: a guard cannot be given two shifts at the same time, as a one-off or as a pattern.
export default async function ({ page, expect, openAs, shot, note, world, settle }) {
  await openAs('admin', '/schedules')
  const busy = 'Satpam sudah memiliki shift pada waktu itu.'
  const date = new Date(Date.now() + 30 * 864e5).toISOString().slice(0, 10)

  const oneOff = async (from, to) => {
    await page.getByRole('button', { name: 'Shift sekali' }).first().click()
    const dlg = page.getByRole('dialog', { name: 'Shift sekali baru' })
    await dlg.getByRole('combobox').selectOption({ index: 1 })
    await dlg.getByLabel('Tanggal').fill(date)
    await dlg.getByLabel('Mulai').fill(from)
    await dlg.getByLabel('Selesai').fill(to)
    await dlg.getByRole('button', { name: 'Simpan' }).click()
    return dlg
  }
  await expect(await oneOff('08:00', '16:00')).toBeHidden()
  const count = (await world()).shifts.length
  const dlg = await oneOff('15:00', '20:00')
  await expect(dlg.getByText(busy)).toBeVisible()
  await shot('one-off refused')
  expect((await world()).shifts.length).toBe(count)
  await dlg.getByRole('button', { name: 'Batal' }).click()

  const pattern = async () => {
    await page.getByRole('button', { name: 'Buat pola shift' }).first().click()
    const d = page.getByRole('dialog', { name: 'Buat pola shift' })
    await d.getByRole('combobox').selectOption({ index: 1 })
    await d.getByLabel('Mulai', { exact: true }).fill('02:00')
    await d.getByLabel('Selesai', { exact: true }).fill('03:00')
    await d.getByRole('button', { name: 'Simpan pola' }).click()
    return d
  }
  await expect(await pattern()).toBeHidden()
  await settle()
  const again = await pattern()
  await expect(again.getByText(busy)).toBeVisible()
  await shot('pattern refused')
  note('second one-off and second pattern at the same hours are refused with the Indonesian message')
}
