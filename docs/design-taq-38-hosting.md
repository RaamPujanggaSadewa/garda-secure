# TAQ-38: managed hosting, decision options

Status: **proposed**. Nothing here is decided or built; the choice is the owner's. Written against `init` at `a18f6e6`.

Words: **operator** = the project operator who would run GARDA for others. **Vendor** = the security company that buys
it (one install). **Client** = the vendor's customer.
The [runbook](runbook.md) says "operator" for whoever runs the server, today the vendor's own staff.

## 1. Today

GARDA is sold and built as self-hosted: one Docker Compose server, data on the vendor's premises (PRD NFR-01, NFR-02;
[README](../README.md); [sales guide](sales-guide/), which says the company's on-premise server "or a designated server",
not a third-party cloud). Facts that shape every option:

- [`install.sh`](../install.sh) sets up one stack per server (fixed ports 80, 443, 9443) and builds the images there.
  It does not upgrade or change the firewall. There is no release tag yet, so `deploy.sh` and the CD path are not
  usable; an installed server is updated by hand, rebuilding from source (runbook §7, `VERSION=dev`).
- The CD workflow deploys to **one** server (one `production` environment). Nothing manages several.
- `platform-admin` and `.env` are install-wide: channels, backups and ops alerts (runbook §2).
- Monitoring is per server, bound to localhost (runbook §8). There is no fleet view.
- Backups: RPO 24 h, RTO 4 h. The off-site copy goes to a **mounted path**; getting it to another building is manual
  (runbook §5, `infra/docker-compose.ops.yml`).
- One node, no failover. The load test covers 2 sites and 10 guards on a local machine ([load-test.md](load-test.md)).
- The product has no metering or billing.
- The repository is public but **not open source**: [LICENSE](../LICENSE) reserves all rights, and using, deploying or
  hosting GARDA needs prior written permission (D-105). The wording is a **draft that a lawyer has yet to check**.
- Third-party parts keep their own licences. The stack runs AGPL software (Silo, `mc`) and not all notices ship with the
  images yet (D-107): the same lawyer should look at this, above all before C or handing over image bundles.

## 2. Options

| | Model | Server and account | Operator can see data | For | Against | Effort to start |
|---|---|---|---|---|---|---|
| **A** | Not offered. Self-hosted only; installation help at most | vendor's | only if the vendor shows it | no duty of running others' data | vendors without IT staff may not buy | none |
| **B** | Managed on the vendor's server: operator installs, updates, watches, restores | vendor's (premises or its own cloud account) | yes, while it has access | service income without hosting | each server differs; remote access to arrange | small |
| **C** | Hosted, one dedicated server per vendor | operator's | yes, always | vendor needs no server or IT staff; operator controls one kind of environment | operator carries uptime, security and cost | large |
| D | Hosted, one install shared by several vendors | operator's | yes, all vendors | fewest servers | no isolation between vendors | very large |

Effort is a rough ranking, not an estimate.

### What each needs

**A.** Nothing new in the product. State in the contract or sales material that running the server is the vendor's job.
The vendor still needs written permission to use and deploy GARDA, in every model (an operator other than the copyright
holder needs it too).

**B.**
- A release and pullable images ([TAQ-37 design](design-taq-37-update-restore.md) §2).
- Agreed remote access (VPN or SSH key per vendor, removable by the vendor). The Keycloak admin console is limited to
  `ADMIN_ALLOW_CIDRS` or an SSH tunnel (runbook §2).
- Per-vendor deploy target: today's CD takes one, so deploy by hand with `infra/scripts/deploy.sh`.
- `ALERT_*` and ops-alert recipients pointing at the operator (runbook §4, §8). A server that is off sends nothing, so
  an outside uptime check on `/ready` is also needed; the product has none.
- **On the vendor's premises,** PRD NFR-01 and NFR-02 stay true. **In the vendor's cloud account** they do not: that
  variant needs the same PRD and sales wording change as C.
- **Tamper evidence gets weaker** (also in C). The signer key is kept out of backups so that whoever holds the database
  backups does not also hold the key (runbook §10). An operator with root reaches both. Independence then rests on
  clients pinning the key fingerprint and on signed heads copied to storage the operator cannot change
  (`signer export`; automatic delivery, TAQ-22, is not built).
- With client companies on, `PLATFORM_ADMIN_REALMS` must be exactly `VENDOR_REALM` or the API does not start (runbook
  §2). The operator's `platform-admin` account then lives in the vendor's own realm and must be removed at the end. If it
  also holds `admin`, `supervisor` or `hr` there, it sees every client (D-104).

**C.** Everything in B, plus:
- A PRD change (NFR-01, NFR-02) and new sales wording.
- A public DNS name and certificate per vendor. `scripts/acme.sh` was tested against a test CA; the runbook records no
  run against Let's Encrypt itself (§6).
- A cloud firewall (Docker bypasses `ufw`, runbook §1) and disk encryption set up by hand (runbook §5).
- Off-site storage in a second location for every server.
- **Every site depends on its internet link.** Tablets queue records offline, but an SOS reaches the server only once
  the tablet has a connection. A premises server avoids this only for sites on its own network; remote sites need
  internet either way, and e-mail and WhatsApp alerts need the server's internet.
- An exit path: hand the vendor its dumps, photos, `.env` and signer key. The runbook covers disaster restore, not
  handover.

**D.** Not realistic with this product: one set of channels, secrets, backups and signer key per install, and one
`VENDOR_REALM`, whose staff see every realm (D-104, [TAQ-25 design](design-taq-25-multi-client.md)). A restore would
roll back every vendor. It needs a second tenancy level above the client companies.

## 3. Pricing structure (B and C)

| Option | For | Against |
|---|---|---|
| Flat monthly fee per install, plus a one-off setup fee | simple, matches one stack per vendor; no metering needed | large vendors pay the same as small |
| Tiers by active sites or guards | follows the vendor's size | counted by hand: the owner chose no metering for now (TAQ-25 choice F) |
| Prepaid support hours, no subscription | low commitment; fits A and B | no steady income, updates get postponed |

Decide separately whether infrastructure, WhatsApp messages and tablet management (MDM) are inside the fee or passed
through at cost. This document gives no prices. **The owner has to find out:**

- server, storage, backup and traffic cost in the intended region;
- Meta's current WhatsApp message price and the volume of a typical vendor;
- real hours per vendor per month (the PRD target of under 2 h a week is a goal, not a measurement);
- what vendors would pay, from talking to some, and what comparable services charge;
- tax, invoicing, insurance and legal costs, and whether a company entity is required.

## 4. Support scope

| Level | Covers | Realistic for |
|---|---|---|
| Business hours | incidents, updates, monthly restore drill; response time, no uptime promise | one person |
| Extended | plus evenings and weekends for outages | two people sharing |
| 24x7 | plus night response for SOS delivery | a rota; do not sell it with one person |

Write down in any contract: what is covered (server and app, not the site's network, tablets, WhatsApp or mail
provider), that SOS notifications are not an emergency service, maintenance windows, RPO and RTO, and who answers the
vendor's own users. PRD NFR-04's 99.5 % was set for a LAN server; do not copy it into a hosting promise unmeasured.

## 5. UU PDP (Law 27/2022): points to check with a lawyer

This is a list of questions, not legal advice. The product processes guard names and IDs, selfies, GPS positions,
visitor ID numbers and photos, and incident photos.

- Roles: is the vendor the controller and the operator a processor? Where does the client stand? Does B change the
  answer compared with C?
- Written processing agreement: instructions, sub-processors (hosting, mail, Meta; Google for tablet push, which
  carries guard and site names in readable form; Google, Mozilla, Apple and Microsoft for browser push, which see
  metadata only, runbook §4), audit, return and deletion at the end.
- Breach notice: we understand the law sets 3 x 24 hours, to the data subject and the authority (to be confirmed).
  When does the clock start, who notifies, and how fast must the processor tell the controller?
- Are selfies or any other field "specific" (sensitive) data? Is an impact assessment or a data protection officer
  required?
- Where may data be stored? Rules for servers outside Indonesia, and any client or sector demand for local storage.
- Must a hosting operator register as an electronic system operator (PSE)?
- Status of the implementing regulation and supervisory authority at signing time.
- Retention and requests from data subjects. Defaults are in runbook §10, but evidence photos and `audit_log` are
  kept, off-site snapshots hold deleted data up to 12 months, and there is no function to erase one guard's data or to export
  everything held about one person. Is that acceptable?

## 6. Operations checklist per vendor (B and C)

Before:
- [ ] Contract, written permission under `LICENSE`, processing agreement and support scope signed
- [ ] Incident and breach procedure with contacts on both sides, fitted to the notice period (§5)
- [ ] Server sized (runbook §1), disk encrypted, firewall: 80, 443, 9443 only; admin access by VPN or SSH
- [ ] DNS name; install a pinned release; certificate and its renewal job
- [ ] `.env` and signer key copy stored per vendor, apart from the server, holder as agreed (choice 5)
- [ ] Key fingerprint given to the vendor and its clients on paper or in person; `CHAIN_KEY_PINS` set (runbook §10)
- [ ] `PLATFORM_ADMIN_REALMS` set (= `VENDOR_REALM` if used); named accounts with OTP, no shared ones
- [ ] Master realm hardened: bootstrap admin removed, break-glass admin, automation client; `ADMIN_ALLOW_CIDRS`
  limited (runbook §2)
- [ ] Retention periods (`RETENTION_*`) agreed with the vendor and set (runbook §10)
- [ ] SMTP and WhatsApp (whose accounts?), notification rules, live delivery test (runbook §4)
- [ ] Off-site backup in another location; full restore drill passed (runbook §5)
- [ ] Alerts and outside uptime check reach the operator; a test alert received
- [ ] Tablet APK for this server, signing key safe, MDM (runbook §3)

Monthly: restore drill, alerts and disk, updates (runbook §7), staff access review. Quarterly: full restore drill.
Daily until TAQ-22 exists, on a schedule you set up: `signer export` copied off the server (runbook §10).

End of contract: hand over data and proof packs, remove operator access, delete data and backups as agreed, record it.

## 7. Recommendation

1. **Now: A as the product, with B on the vendor's premises as an optional paid service** for a vendor that asks. It
   keeps data where the PRD and the sales material say it is, needs no hosting platform, and shows what operating a
   customer costs. The operator still has data access, so the agreement in §5 is needed. B in a cloud account only
   after the PRD and sales wording change.
2. **Before taking money for B:** have a lawyer check `LICENSE` and word the vendor's written permission, publish a first
   release, run one vendor for a few months and record the hours.
3. **Consider C later**, one server per vendor, only if several vendors cannot or will not run a server, and after the
   lawyer's answers, a second-location backup, outside monitoring, signed heads delivered off the server, and a second
   person for support.
4. **Not D.**

## 8. Owner choices

None of these is decided here.

| | Question | Recommendation |
|---|---|---|
| 1 | Which model: A, B, C? | A, with B on premises on request |
| 2 | What written permission does a paying vendor get (the repository is proprietary, D-105)? | settle with a lawyer first, with the draft `LICENSE` and §5 |
| 3 | Pricing structure (§3) | setup fee plus flat monthly per install |
| 4 | Support level (§4) | business hours |
| 5 | Who holds the offline signer key copy in a managed install? Runbook §10 keeps it from whoever holds the database backups, which in B is the vendor and the operator | a third party named in the contract; clients keep the fingerprint and exports |
| 6 | Whose WhatsApp Business account? | the vendor's: its number and its recipients |
