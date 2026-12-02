import { readdirSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

// TAQ-54: terminology rules of docs/glossary.md, enforced over every UI string.
// New violations fail. Today's violations live in ALLOWED until TAQ-55 fixes the
// copy; each entry is "<file>::<key>::<rule>" and the list may only shrink.
const dir = resolve(__dirname)
const files = readdirSync(dir).filter((f) => /^(?:[\w.]+\.)?(?:id|en)\.ts$/.test(f) && !f.includes('.test.'))

type Rule = { name: string; lang: 'id' | 'en' | 'both'; re: RegExp }
const RULES: Rule[] = [
  { name: 'galat', lang: 'id', re: /\bgalat\b/i },
  { name: 'sinkron', lang: 'id', re: /sinkron/i },
  { name: 'mnt', lang: 'id', re: /\bmnt\b/i },
  { name: 'petugas', lang: 'id', re: /\bpetugas\b/i },
  { name: 'silakan', lang: 'id', re: /\bsilakan\b/i },
  { name: 'e-mail', lang: 'both', re: /\be-mail\b/i },
  { name: 'EMAIL', lang: 'both', re: /\bEMAIL\b/ },
  { name: 'NIK/ID', lang: 'both', re: /NIK\/ID/ },
  { name: 'exclamation', lang: 'both', re: /!/ },
]

/** [file, key, value] of every `'key': 'value'` entry of a dictionary file. */
export function entries(file: string): [string, string, string][] {
  const text = readFileSync(resolve(dir, file), 'utf8')
  const re = /'([\w.-]+)':\s*('(?:[^'\\]|\\.)*'|"(?:[^"\\]|\\.)*"|`[^`]*`)/g
  return [...text.matchAll(re)].map((m) => [file, m[1], m[2].slice(1, -1)])
}

export function violations(): string[] {
  const out: string[] = []
  for (const f of files) {
    const lang = /(?:^|\.)id\.ts$/.test(f) ? 'id' : 'en'
    for (const [file, key, value] of entries(f)) {
      for (const r of RULES) {
        if ((r.lang === 'both' || r.lang === lang) && r.re.test(value)) out.push(`${file}::${key}::${r.name}`)
      }
    }
  }
  return out.sort()
}

// TODO(TAQ-55): remove entries as the copy is fixed.
const ALLOWED: string[] = [
  'admin.en.ts::adm.ch.email::e-mail',
  'admin.en.ts::adm.ch.hint.user::e-mail',
  'admin.en.ts::adm.ch.testEmail::e-mail',
  'admin.en.ts::adm.rule.hintEmail::e-mail',
  'admin.en.ts::adm.rule.intro::e-mail',
  'admin.en.ts::adm.rule.introNoSite::e-mail',
  'admin.en.ts::adm.set.channelsDesc::e-mail',
  'admin.en.ts::adm.set.rulesDesc::e-mail',
  'admin.en.ts::adm.site.hint.lang::e-mail',
  'admin.id.ts::adm.dev.activeDesc::sinkron',
  'admin.id.ts::adm.dev.how3Body::petugas',
  'admin.id.ts::adm.dev.intro::petugas',
  'admin.id.ts::adm.dev.lastSeen::sinkron',
  'admin.id.ts::adm.dev.neverSeen::sinkron',
  'admin.id.ts::adm.dev.rejectBody::sinkron',
  'admin.id.ts::adm.dev.resetBody::petugas',
  'admin.id.ts::adm.dev.revokeBody::petugas',
  'admin.id.ts::adm.dev.revokeBody::sinkron',
  'admin.id.ts::adm.dev.revokedDesc::sinkron',
  'admin.id.ts::adm.dev.siteHint::petugas',
  'admin.id.ts::adm.ev.absent::petugas',
  'admin.id.ts::adm.ev.absentDesc::petugas',
  'admin.id.ts::adm.ev.defectDesc::petugas',
  'admin.id.ts::adm.ev.incidentDesc::petugas',
  'admin.id.ts::adm.ev.late::petugas',
  'admin.id.ts::adm.ev.lateDesc::petugas',
  'admin.id.ts::adm.ev.sosDesc::petugas',
  'admin.id.ts::adm.log.empty::petugas',
  'admin.id.ts::adm.rep.incidents.empty::petugas',
  'admin.id.ts::adm.rep.kpi.empty::petugas',
  'admin.id.ts::adm.rep.kpi.emptyTitle::petugas',
  'admin.id.ts::adm.rep.kpi.q::petugas',
  'admin.id.ts::adm.rep.kpi.title::petugas',
  'admin.id.ts::adm.rep.mon.stat.daysSub::petugas',
  'admin.id.ts::adm.rep.mon.total::petugas',
  'admin.id.ts::adm.rep.monthly.empty::petugas',
  'admin.id.ts::adm.rep.monthly.q::petugas',
  'admin.id.ts::adm.rep.openGuards::petugas',
  'admin.id.ts::adm.rep.patrol.empty::petugas',
  'admin.id.ts::adm.rep.stat.guards::petugas',
  'admin.id.ts::adm.rep.stat.guardsLabel::petugas',
  'admin.id.ts::adm.rep.stat.hoursPerGuard::petugas',
  'admin.id.ts::adm.rule.sosWarn::petugas',
  'admin.id.ts::adm.site.empty::petugas',
  'admin.id.ts::adm.site.hint.operational::petugas',
  'admin.id.ts::adm.site.hint.window::petugas',
  'admin.id.ts::adm.site.intro::petugas',
  'admin.id.ts::adm.site.minutes::mnt',
  'admin.id.ts::adm.site.windowVal::mnt',
  'en.ts::ch.smtp::e-mail',
  'en.ts::channel.email::e-mail',
  'en.ts::rule.recipientHintEmail::e-mail',
  'id.ts::att.earlyOutMin::mnt',
  'id.ts::att.lateMin::mnt',
  'id.ts::att.reviewHint::sinkron',
  'id.ts::ch.smtp::e-mail',
  'id.ts::channel.email::e-mail',
  'id.ts::common.guard::petugas',
  'id.ts::common.minutes::mnt',
  'id.ts::dev.confirmRevoke::sinkron',
  'id.ts::event.absent::petugas',
  'id.ts::grd.edit::petugas',
  'id.ts::grd.empty::petugas',
  'id.ts::grd.new::petugas',
  'id.ts::grd.pinSaved::petugas',
  'id.ts::grd.pinSaved::sinkron',
  'id.ts::grd.readOnly::petugas',
  'id.ts::grd.showAll::petugas',
  'id.ts::grd.title::petugas',
  'id.ts::log.error::galat',
  'id.ts::nav.guards::petugas',
  'id.ts::pat.sla::mnt',
  'id.ts::rep.kpi::petugas',
  'id.ts::role.guard::petugas',
  'id.ts::rule.recipientHintEmail::e-mail',
  'id.ts::sch.noGuards::petugas',
  'id.ts::site.absentAfter::mnt',
  'id.ts::site.clockWindow::mnt',
  'id.ts::site.earlyOutGrace::mnt',
  'id.ts::site.idleLock::mnt',
  'id.ts::site.lateGrace::mnt',
  'ops.id.ts::ops.def.emptyBody::petugas',
  'ops.id.ts::ops.def.hint::petugas',
  'ops.id.ts::ops.dur.hm::mnt',
  'ops.id.ts::ops.dur.m::mnt',
  'ops.id.ts::ops.inc.emptyBody::petugas',
  'ops.id.ts::ops.inc.subtitle::petugas',
  'ops.id.ts::ops.inc.subtitleRo::petugas',
  'ops.id.ts::ops.pat.cpIntro::petugas',
  'ops.id.ts::ops.pat.gpsAuto::petugas',
  'ops.id.ts::ops.pat.histEmptyBody::petugas',
  'ops.id.ts::ops.pat.liveEmptyBody::petugas',
  'ops.id.ts::ops.pat.minShort::mnt',
  'ops.id.ts::ops.pat.routesEmptyBody::petugas',
  'ops.id.ts::ops.pat.routesHint::petugas',
  'ops.id.ts::ops.pat.slaRange::mnt',
  'ops.id.ts::ops.pat.slaSingle::mnt',
  'ops.id.ts::ops.pat.subtitle::petugas',
  'ops.id.ts::ops.pat.subtitleRo::petugas',
  'ops.id.ts::ops.sos.emptyBody::petugas',
  'ops.id.ts::ops.sos.unackHint::petugas',
  'ops.id.ts::ops.sos.unverifiedAck::petugas',
  'ops.id.ts::ops.vis.emptyBody::petugas',
  'patrol2.id.ts::p2.inc.changedHint::petugas',
  'patrol2.id.ts::p2.qr.step3::petugas',
  'patrol2.id.ts::p2.rep.kpi.scheduleHint::petugas',
  'patrol2.id.ts::p2.sch.empty::petugas',
  'patrol2.id.ts::p2.sch.graceText::mnt',
  'people.id.ts::ppl.att.earlyBy::mnt',
  'people.id.ts::ppl.att.emptyBody::petugas',
  'people.id.ts::ppl.att.lateBy::mnt',
  'people.id.ts::ppl.att.noMatchTitle::petugas',
  'people.id.ts::ppl.att.reasonPlaceholder::petugas',
  'people.id.ts::ppl.att.reviewEmptyBody::sinkron',
  'people.id.ts::ppl.grd.add::petugas',
  'people.id.ts::ppl.grd.addSubmit::petugas',
  'people.id.ts::ppl.grd.emptyBody::petugas',
  'people.id.ts::ppl.grd.emptyBodyRo::petugas',
  'people.id.ts::ppl.grd.emptyTitle::petugas',
  'people.id.ts::ppl.grd.filterLabel::petugas',
  'people.id.ts::ppl.grd.formIntro::petugas',
  'people.id.ts::ppl.grd.keycloakHint::petugas',
  'people.id.ts::ppl.grd.noMatchTitle::petugas',
  'people.id.ts::ppl.grd.noPinBanner::petugas',
  'people.id.ts::ppl.grd.pinIntro::petugas',
  'people.id.ts::ppl.grd.readOnly::petugas',
  'people.id.ts::ppl.grd.searchLabel::petugas',
  'people.id.ts::ppl.grd.showing::petugas',
  'people.id.ts::ppl.grd.siteHint::petugas',
  'people.id.ts::ppl.grd.statusHint::petugas',
  'people.id.ts::ppl.grd.subtitle::petugas',
  'people.id.ts::ppl.sch.hasAttendance::petugas',
  'people.id.ts::ppl.sch.idle::petugas',
  'people.id.ts::ppl.sch.noGuardsBody::petugas',
  'people.id.ts::ppl.sch.noGuardsTitle::petugas',
  'people.id.ts::ppl.sch.oneOffIntro::petugas',
  'people.id.ts::ppl.sch.patternIntro::petugas',
  'people.id.ts::ppl.sch.pickGuard::petugas',
  'platform.en.ts::plat.infoChannels::e-mail',
  'platform.en.ts::plat.opsRulesNote::e-mail',
  'platform.id.ts::aud.actorPh::petugas',
  'platform.id.ts::aud.guard::petugas',
  'platform.id.ts::aud.res.guards::petugas',
  'platform.id.ts::flag.backdated_on_time.desc::petugas',
  'platform.id.ts::flag.guard_unverified.desc::petugas',
  'platform.id.ts::flag.guard_unverified::petugas',
  'platform.id.ts::flag.late_sync::sinkron',
  'platform.id.ts::flag.too_fast.desc::petugas',
  'platform.id.ts::plat.infoChannels::e-mail',
  'platform.id.ts::plat.opsRulesNote::e-mail',
  'push.id.ts::push.devices.lastError::galat',
  'push.id.ts::push.ev.absent.desc::petugas',
  'push.id.ts::push.ev.absent::petugas',
  'push.id.ts::push.ev.defect_opened.desc::petugas',
  'push.id.ts::push.ev.device_pending.desc::petugas',
  'push.id.ts::push.ev.device_unhealthy.desc::galat',
  'push.id.ts::push.ev.device_unhealthy.desc::sinkron',
  'push.id.ts::push.ev.incident_high.desc::petugas',
  'push.id.ts::push.ev.late_clock_in.desc::petugas',
  'push.id.ts::push.ev.late_clock_in::petugas',
  'push.id.ts::push.ev.sos.desc::petugas',
  'users.en.ts::acc.ra.VERIFY_EMAIL::e-mail',
  'users.en.ts::acc.role.platform-admin::e-mail',
  'users.en.ts::acc.usr.deliveryInvite::e-mail',
  'users.en.ts::acc.usr.email::e-mail',
  'users.en.ts::acc.usr.inviteFailed::e-mail',
  'users.en.ts::acc.usr.resetByEmail::e-mail',
  'users.en.ts::acc.usr.resetNoEmail::e-mail',
  'users.en.ts::acc.usr.searchPlaceholder::e-mail',
  'users.id.ts::acc.dev.disableBody::sinkron',
  'users.id.ts::acc.health.clockValue::mnt',
  'users.id.ts::acc.health.fix.outboxStuck::sinkron',
  'users.id.ts::acc.health.fix.rosterBlocked::petugas',
  'users.id.ts::acc.health.fix.rosterBlocked::sinkron',
  'users.id.ts::acc.health.fix.rosterOld::petugas',
  'users.id.ts::acc.health.issue.rosterBlocked::petugas',
  'users.id.ts::acc.health.issue.rosterOld::petugas',
  'users.id.ts::acc.health.lastSync::sinkron',
  'users.id.ts::acc.health.roster::petugas',
  'users.id.ts::acc.ra.VERIFY_EMAIL::e-mail',
  'users.id.ts::acc.role.admin::petugas',
  'users.id.ts::acc.role.hr::petugas',
  'users.id.ts::acc.role.platform-admin::e-mail',
  'users.id.ts::acc.usr.deliveryInvite::e-mail',
  'users.id.ts::acc.usr.email::e-mail',
  'users.id.ts::acc.usr.emailHint::e-mail',
  'users.id.ts::acc.usr.emptyBody::petugas',
  'users.id.ts::acc.usr.inviteFailed::e-mail',
  'users.id.ts::acc.usr.resetByEmail::e-mail',
  'users.id.ts::acc.usr.resetNoEmail::e-mail',
  'users.id.ts::acc.usr.searchPlaceholder::e-mail',
  'ux.en.ts::setup.allDone::exclamation',
  'ux.en.ts::setup.step.notif.body::e-mail',
  'ux.id.ts::setup.allDone::exclamation',
  'ux.id.ts::setup.step.guards.body::petugas',
  'ux.id.ts::setup.step.guards.cta::petugas',
  'ux.id.ts::setup.step.guards.status::petugas',
  'ux.id.ts::setup.step.guards.title::petugas',
  'ux.id.ts::today.act.absent::petugas',
  'ux.id.ts::welcome.noAccess::silakan',
]

describe('glossary: banned words', () => {
  it('scans the dictionaries', () => {
    expect(files.length).toBeGreaterThan(10)
    expect(entries('id.ts').length).toBeGreaterThan(50)
  })
  it('has no violations outside the allowlist', () => {
    const fresh = violations().filter((v) => !ALLOWED.includes(v))
    expect(fresh).toEqual([])
  })
  it('keeps the allowlist honest (no entry that is already fixed)', () => {
    const now = new Set(violations())
    expect(ALLOWED.filter((a) => !now.has(a))).toEqual([])
  })
})
