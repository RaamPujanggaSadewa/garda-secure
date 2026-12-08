# Release notes

What an operator or a user must know before a release is deployed. Newest first;
the CD workflow does not read this file.

## Next release: client logins (TAQ-25)

- **Every existing client user must set up an authenticator app.** This covers every
  `client-readonly` account in every realm, not only new ones. At their next sign-in
  after the deploy they are asked to scan a QR code, and they cannot get in without
  it. Tell them before the deploy. A browser that is already signed in keeps working
  until its session ends (30 minutes idle, 10 hours at most).
- **Client users no longer see employee ID numbers**: not on screen, not in CSV or
  Excel exports, and not in the daily recap e-mail of a site that belongs to a
  client company.
- With `VENDOR_REALM` set, a `client-readonly` user of the vendor realm must belong
  to a client company. Existing ones without one keep only the sites listed on
  their account (none listed: they see nothing). See the runbook, §2 *Client users*.
- Client users are created and changed through the API until the web screens ship.
- Guard names and attendance now go to a third party. Whether UU PDP allows that for
  each client is **the owner's check**, not something the software decides.
- Before rolling back to an older release, run `sh scripts/client-rollback-check.sh`
  (runbook §7, step 0).
