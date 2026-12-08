# TAQ-37 design: starting an update or a restore from the web

Status: **proposed**; nothing here is built. The choice is the owner's. Written against `init` at `a07317b`.
Built already (D-099): the read-only *Settings → System status* page and the restore drills (runbook §5).

## 1. Today

- Update: `infra/scripts/deploy.sh vX.Y.Z`, by hand or by the CD workflow over SSH after a reviewer approves
  (runbook §7). It dumps both databases, pulls the images and starts them. **Rollback is manual**: it prints the
  steps.
- Restore: `infra/scripts/restore-db.sh`, by hand, with a typed confirmation.
- No container of the web path (nginx, web, API, worker) can run anything on the host.
- A full takeover of the API already reaches a lot: its environment holds `SETTINGS_ENCRYPTION_KEY`, the database
  owner password, the MinIO and Redis credentials and the Web Push private key, and it has the Keycloak admin-client
  secrets, so the application's data and the web users can be read and changed.
  It does not reach the host, the `.env` file itself (and what only that holds, such as the off-site and database
  superuser passwords) or the signer key, which is what shows that records were rewritten. **Any trigger gives some
  of that up.**

## 2. What is missing before a button could work at all

1. There is no release yet. A server set up by `install.sh` builds `VERSION=dev` and `deploy.sh` refuses it.
2. A server must be able to pull the images by itself. Today the CD job lends it a short-lived registry token;
   without it the packages must be public, or a long-lived token stored on the server.
3. Tags are not signed and the digest check is skipped for a deploy started on the server.
4. "Rollback" is only simple without a migration: the older image does not start on a newer schema, and restoring
   the pre-deploy dump loses the records written since and makes the signer refuse to sign (D-071). Since D-097 the
   runbook undoes a migration with its down script, by hand. An automatic rollback needs a tested one for every
   release, run by the thing that does the update.

## 3. Options

| | How | The web side can | Cost and limits |
|---|---|---|---|
| **0. Keep CLI and CD** | as today; the status page says when to act | read only | none. The operator needs SSH or GitHub |
| **1. Link to the CD run** | the page links to the workflow in GitHub; sign-in and approval stay there | nothing new | small. Only for servers CD can reach by SSH; no restore |
| **2. Host agent pulls a request** | a root systemd timer on the host reads one request file ("update to vX.Y.Z") that the API writes to a dedicated volume; the agent checks it itself and runs `deploy.sh` | ask for an update to a published release | an agent, install and upgrade of the agent, signed releases, a result channel back. Weeks, not days |
| 3. Docker socket or updater container | the API, or a sidecar it talks to, holds `/var/run/docker.sock` | **anything, as root** | rejected: an API bug becomes host takeover |
| 4. API holds an SSH key or calls a host service | the API connects to the host | whatever that key or service allows | rejected: a secret in the exposed container, and a listener on the host |

## 4. Threat model (what a trigger adds)

Worth protecting beyond what the API already holds: root on the host, `.env` (every password), the signer key (the proof that records
were not rewritten), the data of every client company, and the service itself (SOS delivery).

| Attacker | Against option 2 | Against a web **restore** |
|---|---|---|
| Stolen or phished operator session, or XSS in the web app | can start updates at will (downtime). Limited to newer published releases | can roll every client back to an old dump: records, audit log and users since then are gone |
| A client company's admin who gets `platform-admin` in their realm | the same, if `PLATFORM_ADMIN_REALMS` is empty | the same, against their vendor and every other client |
| Takeover of the API container | can write the request file without any user. The agent's own checks are the only barrier | replaces data without any user, and can use it to hide what was done |
| Someone who can push a tag or an image to the registry | runs as root on every server that updates. True today for a manual update too, but a button removes the look at what changed | not affected |
| Bad release | outage with no shell open to fix it | not affected |

Minimum rules if option 2 is built: the request holds a version and nothing else; the agent accepts only a release
tag newer than the running one, on `init`, with verified signatures and digests; one update at a time and a minimum
interval; the API asks for a fresh sign-in with OTP and `platform-admin` of the operator realm, and refuses to offer
the button while `PLATFORM_ADMIN_REALMS` is empty; every request and result goes to the audit log and to the ops
alert recipients; off by default, enabled on the host.

## 5. Recommendation

1. **Now: option 0**, with the status page. One operator, one server per vendor, and an update every few weeks do not
   justify a path from the web to root.
2. **Next, whatever the choice:** publish a first release and make its images pullable (§2.1, 2.2). Without that
   neither the "newest release" card nor any update path is useful on installed servers.
3. **If operators without SSH become real:** option 2 for **updates only**, after §2 is closed. Option 1 is enough
   where CD already reaches the server.
4. **Never a restore button.** A restore is rare, destroys data, and needs a person to judge which dump and what is
   lost. It stays on the server, with the drills of runbook §5 as practice.

TAQ-37 asks for "trigger update and restore safely". Under this recommendation that part is answered with "from the
server, not from the web"; if that is not acceptable, say which of the above to build.

## 6. Owner choices

| | Question | Recommendation |
|---|---|---|
| A | Trigger from the web: 0, 1 or 2? | 0 now |
| B | Restore from the web at all? | no |
| C | Are the release images public? | yes (the repository already is) |
| D | May the status page ask GitHub for the newest release tag by default? (built so; `UPDATE_CHECK_URL=off` disables) | yes |
