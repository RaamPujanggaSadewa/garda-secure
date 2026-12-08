// Reports: a client user sees guards without employee ID numbers, on screen and
// in the CSV download; HR sees them (positive control). Proof of the demo mock
// only: the API rule is proven by backend/internal/integration/client_login_test.go.
import fs from 'node:fs'
import path from 'node:path'

export default async function ({ page, expect, openAs, shot, note, download, evidenceDir }) {
  const id = /GS-\d{4}/
  const csv = async () => {
    await page.getByRole('button', { name: /^Unduh/ }).click()
    const file = await download(() => page.getByRole('button', { name: /CSV/ }).click())
    return fs.readFileSync(path.join(evidenceDir, file), 'utf8')
  }
  for (const tab of ['monthly', 'daily']) {
    for (const role of ['hr', 'client-readonly']) {
      await openAs(role, `/reports?tab=${tab}`)
      const main = await page.locator('main').innerText()
      await shot(`${tab} ${role}`)
      const text = await csv()
      if (role === 'hr') {
        expect(main).toMatch(id)
        expect(text).toMatch(id)
        expect(text).toContain('employee_id')
      } else {
        expect(main).not.toMatch(id)
        expect(text).not.toMatch(id)
        expect(text).not.toContain('employee_id')
        expect(text).toContain('guard_name')
      }
      note(`${tab} as ${role}: CSV header ${text.split('\r\n')[0]}`)
    }
  }
}
