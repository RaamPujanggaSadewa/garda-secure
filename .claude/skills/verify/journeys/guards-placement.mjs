// TAQ-30: place a guard at a second location, see them there, and hit the overlap rule from that side.
export default async function ({ page, expect, openAs, goto, shot, note, world, settle }) {
  await openAs('admin', '/guards')
  const edit = () => page.getByRole('button', { name: /^Ubah — Budi Santoso/ }).first().click()
  const dlg = page.getByRole('dialog', { name: 'Ubah satpam' })
  await edit()
  await dlg.getByLabel('Kantor Pusat Sudirman').check()
  await shot('placement ticked')
  await dlg.getByRole('button', { name: 'Simpan' }).click()
  await expect(dlg).toBeHidden()
  const budi = (await world()).guards.find((g) => g.name === 'Budi Santoso')
  expect(budi.site_ids.length).toBe(1)
  await page.getByLabel('Tampilkan satpam semua lokasi').check()
  await settle()
  await expect(page.getByRole('row', { name: /Budi Santoso/ })).toContainText('Gudang Cikarang, Kantor Pusat Sudirman')
  await shot('both locations in the list')

  await edit()
  await expect(dlg.getByLabel('Kantor Pusat Sudirman')).toBeChecked()
  await dlg.getByLabel('Kantor Pusat Sudirman').uncheck()
  await dlg.getByRole('button', { name: 'Simpan' }).click()
  await expect(dlg).toBeHidden()
  await expect(page.getByRole('row', { name: /Budi Santoso/ })).not.toContainText('Kantor Pusat Sudirman')
  await shot('placement removed')
  // Moving the main location and keeping the old one is one save that keeps its shifts.
  const upcoming = (w, guard, site) => w.shifts.filter((s) => s.guard_id === guard && s.site_id === site && Date.parse(s.start_time) > Date.now()).length
  const before = await world()
  const kept = upcoming(before, budi.id, budi.site_id)
  expect(kept).toBeGreaterThan(0)
  await edit()
  await dlg.getByRole('combobox', { name: /^Lokasi/ }).selectOption({ label: 'Kantor Pusat Sudirman' })
  await dlg.getByLabel('Gudang Cikarang').check()
  await dlg.getByRole('button', { name: 'Simpan' }).click()
  await expect(dlg).toBeHidden()
  const after = await world()
  expect(upcoming(after, budi.id, budi.site_id)).toBe(kept)
  await shot('main location moved, old one kept')

  // A location with a running shift cannot be removed.
  const running = after.shifts.find(
    (s) => Date.parse(s.start_time) < Date.now() && Date.parse(s.end_time) > Date.now() && !after.attendance.some((a) => a.shift_id === s.id && a.clock_out_at),
  )
  if (running) {
    const g = after.guards.find((x) => x.id === running.guard_id)
    const other = after.sites.find((s) => s.id !== running.site_id && s.active !== false)
    await page.getByRole('button', { name: new RegExp(`^Ubah — ${g.name}`) }).first().click()
    await dlg.getByRole('combobox', { name: /^Lokasi/ }).selectOption(other.id)
    const old = dlg.getByLabel(after.sites.find((s) => s.id === running.site_id).name)
    if (await old.isChecked()) await old.uncheck()
    await dlg.getByRole('button', { name: 'Simpan' }).click()
    await expect(dlg.getByText(/sedang bertugas di lokasi yang Anda lepas/)).toBeVisible()
    await shot('refused while on duty')
  } else note('no running shift in the demo data right now: the on-duty refusal was not exercised')
  note('placement saved, shown, removed, and the main location moved keeping the old one')
}
