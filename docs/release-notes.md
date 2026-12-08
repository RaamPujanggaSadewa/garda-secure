# Release notes

What an operator or a user must know before a release is deployed. Newest first;
the CD workflow does not read this file.

## Next release: SOS during a shift survives a deactivation (TAQ-66)

- Deactivating a guard who is on a shift no longer cuts off their SOS or clock-out. They stay on that
  site's tablet lock screen, without a PIN, until the shift ends; sign-in and all other records are
  refused as before. No tablet update is needed.

## Next release: client companies and client logins (TAQ-25)

- **With `VENDOR_REALM` set, vendor staff see every client from the moment of the deploy.**
  `admin`, `supervisor` and `hr` of the vendor realm see the sites, guards, tablets,
  records and exports of **every** realm and get their pushes (SOS and incidents
  included); admins also read the audit log of every realm. Check who holds those roles
  in the vendor realm before the deploy, and narrow a person with their `sites`
  (runbook §2 *Vendor staff see every client*). Nothing changes with `VENDOR_REALM` empty.
- **Remove vendor staff through *Users* in the web**, not only in the Keycloak console:
  after a console-only change they can keep getting every client's pushes for 30 days.
- **Every existing client user must set up an authenticator app.** This covers every
  `client-readonly` account in every realm, not only new ones. At their next sign-in
  after the deploy they are asked to scan a QR code, and they cannot get in without
  it. Tell them before the deploy. A browser that is already signed in keeps working
  until its session ends (30 minutes idle, 10 hours at most).
- **Client users no longer see employee ID numbers**: not on screen, and not in CSV or
  Excel exports.
- **The monthly recap e-mail and WhatsApp text no longer carry employee ID numbers, for
  any site and any recipient**, with or without a client company. Tell whoever matches
  the recap to payroll: staff still get the IDs on screen and in the CSV / Excel export
  of *Reports*.
- With `VENDOR_REALM` set, a `client-readonly` user of the vendor realm must belong
  to a client company. Existing ones without one keep only the sites listed on
  their account (none listed: they see nothing). See the runbook, §2 *Client users*.
- Client users are created and changed through the API until the web screens ship.
- Guard names and attendance now go to a third party. Whether UU PDP allows that for
  each client is **the owner's check**, not something the software decides.
- Before rolling back to an older release, run `sh scripts/client-rollback-check.sh`
  (runbook §7, step 0).
