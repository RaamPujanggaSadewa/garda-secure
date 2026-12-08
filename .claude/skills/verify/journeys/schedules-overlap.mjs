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
  await again.getByRole('button', { name: 'Batal' }).click()

  // A one-off, then a pattern over the same hour: the pattern says which days it skipped.
  const soon = new Date(Date.now() + 5 * 864e5).toISOString().slice(0, 10)
  await page.getByRole('button', { name: 'Shift sekali' }).first().click()
  const one = page.getByRole('dialog', { name: 'Shift sekali baru' })
  await one.getByRole('combobox').selectOption({ index: 2 })
  await one.getByLabel('Tanggal').fill(soon)
  await one.getByLabel('Mulai').fill('04:00')
  await one.getByLabel('Selesai').fill('05:00')
  await one.getByRole('button', { name: 'Simpan' }).click()
  await expect(one).toBeHidden()
  await page.getByRole('button', { name: 'Buat pola shift' }).first().click()
  const over = page.getByRole('dialog', { name: 'Buat pola shift' })
  await over.getByRole('combobox').selectOption({ index: 2 })
  await over.getByLabel('Mulai', { exact: true }).fill('04:00')
  await over.getByLabel('Selesai', { exact: true }).fill('05:00')
  await over.getByRole('button', { name: 'Setiap hari' }).click()
  await over.getByRole('button', { name: 'Simpan pola' }).click()
  await expect(over).toBeHidden()
  await page.getByRole('tab', { name: /Pola/ }).click()
  await expect(page.getByText(/Tidak ada shift pada \d+ hari mendatang/).first()).toBeVisible()
  await shot('skipped days on the pattern')
  note('second one-off and second pattern are refused; a pattern over a one-off shows the skipped day')
}
