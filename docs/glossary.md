# Glossary: one word per thing (EN / ID)

Rules for every string the user sees (web `web/src/i18n/*`, tablet `mobile/lib/l10n/*`). Keys and ids are never
renamed; only the displayed text. The rules are enforced by `web/src/i18n/glossary.test.ts` and
`mobile/test/glossary_test.dart` (see "Enforcement"). Decision: D-080.

| Concept | EN | ID | Never |
|---|---|---|---|
| Guard | guard | **Satpam** | Petugas (in ID text) |
| Supervisor | Supervisor | Supervisor | Pengawas |
| Site (a place the client has guards) | site / location | **Lokasi** | |
| GPS position of a record | GPS position | **Posisi GPS** | Lokasi (that is the site) |
| Device that runs the guard app | Tablet | **Tablet** | Perangkat, for the same thing |
| Any device (tablet, phone, browser) | Device | **Perangkat** | Tablet, for a phone or browser |
| Error | error | **kesalahan** | galat |
| Send queued records to the server | Send / sending | **Kirim / mengirim** | sinkron, sinkronisasi |
| Fetch the latest data from the server | Update / refresh | **Perbarui** | sinkron, sinkronisasi |
| Minutes | min | **menit** | mnt |
| Email | email | **email** | E-mail, e-mail, EMAIL |
| Please (a request) | (omit) | state the action directly | Silakan |

## Style

- Plain, specific, active. Say what happened and what to do next.
- No exclamation marks, in either language.
- Do not write "NIK/ID": say "NIK" or "ID" for what the field is.
- "Tablet" is the shared guard tablet; "Perangkat" is the general word. Do not swap them.
- Indonesian is the primary language: write it first, then translate.

## Enforcement

Banned (case-insensitive, in the language noted): `galat`, `sinkron*`, `mnt`, `petugas`, `silakan` (ID only);
`e-mail`, `EMAIL`, `NIK/ID`, `!` (both languages).

Both tests list every string with a banned word. Until the copy fix (TAQ-55) lands, today's violations sit in an
allowlist inside the test (`<file>::<key>::<rule>`): a new violation fails the test, and so does an allowlist entry
that is already fixed, so the list can only shrink. When TAQ-55 empties it, delete the allowlist.
