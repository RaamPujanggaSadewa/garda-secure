# Graphite design system (web dashboard)

**Night Watch · Graphite, brand v1.1 (D-106).** This is the guide for building or
converting a dashboard screen in the new style. It is written so that a developer
or an AI agent can make a new screen look like **Today** (`/`) and **Patrol**
(`/patrol`), the two reference pages, without guessing.

Read [DESIGN.md](DESIGN.md) first: its principles, components and copy rules still
apply. This file adds what is different in Graphite and gives recipes to copy.

- Brand source: repo `garda-design` (`brand.html`, `garda-tokens.css`, the prototype `index.html`).
- Reference pages: `src/pages/Dashboard.tsx` (Today) and `src/pages/Patrol.tsx` + `src/pages/patrol/kit.tsx`.
- Tokens: `src/index.css`, blocks `.theme-graphite` (light) and `.dark .theme-graphite` (dark).

---

## 1. Turn a page on

Graphite is scoped by route. A page uses it when its path is in `GRAPHITE_ROUTES`:

```ts
// src/lib/graphite.ts
export const GRAPHITE_ROUTES = ['/', '/patrol', '/attendance'] as const  // add your route
```

`useGraphite()` in the Layout then puts `theme-graphite` on `<html>`, so the
tokens, the radius, the font and every rule in this guide switch on for that
page, its dialogs and its popovers. Nothing else is needed for the base look:
existing components (`Card`, `Table`, `Button`, `Tabs`, `Segmented`, badges)
already read the tokens.

Then do the **page pass** in section 6: that is where a page becomes calm and
compact. Changing the colours alone does not make a Graphite page.

When a component needs a Graphite-only variant, branch on the route, the way
`kit.tsx` and `Dashboard.tsx` do:

```tsx
const graphite = isGraphiteRoute(useLocation().pathname)
```

Prefer a token or a CSS rule under `.theme-graphite` over a branch in JSX. Branch
only when the markup really differs, as it does for the Patrol Line.

---

## 2. The rules

1. **Gray and white, no blue.** Ink (near black in light mode, white in dark) marks
   what is active, selected or live. Colour means status only.
2. **Red is for SOS and danger only.** The SOS block and the Acknowledge button
   are the loudest things on any page. Nothing else may compete with them.
3. **Sharp corners everywhere.** The radius is 0 on Graphite pages. The only shaped
   element is the **55° cut corner** on the one main action of a screen.
4. **One main action per screen.** It is `variant="primary"`: filled ink with the
   cut corner. Everything else is `secondary` (outline) or `ghost`.
5. **Less text.** One-line titles, no greeting, no sentence under a number, no
   explanation the user has already read. If a label says it, the hint goes.
6. **One line per item.** List rows, notices and cards keep their content on
   one line where they can, and truncate instead of growing.
7. **Actions line up.** The main action in a row or a strip is the last element,
   at the far right. A dismiss ("Nanti saja") sits to its left. Buttons in one
   column share one width.
8. **Selected must be obvious.** A chosen tab, segment or filter is a solid ink
   block with inverted text, never white on light gray.
9. **Numbers are mono.** Counts, times, ratios and IDs use `.num` (IBM Plex Mono,
   tabular figures).
10. **Both themes, always.** Every screen is checked in light and dark.

---

## 3. Tokens

Use the **semantic Tailwind classes**, never hex values (a test forbids hex and
`bg-white` in components). The same class gives the right colour in both themes.

| Use | Class | Light | Dark |
|---|---|---|---|
| Page background | `bg-paper` | Paper `#F6F7F8` | Graphite 925 `#1C1F25` |
| Cards, rows, inputs | `bg-surface` | White | Graphite 900 `#23272E` |
| Main text | `text-gray-900` | Graphite 950 `#16191E` | Frost `#E2E9F1` |
| Secondary text | `text-gray-600` / `text-gray-500` | Slate | Slate 400 |
| Hairlines | `border-gray-200`, `divide-gray-100` | `#E2E5EA` | `#333840` |
| Active / selected / main action | `bg-action text-action-fg` | Ink on white | White on ink |
| Focus ring | `ring-primary-500` (maps to ink) | Ink | White |
| OK / late / overdue / danger | `text-ok`, `text-warn`, `text-overdue`, `text-danger` (+ `bg-*-bg`) | status colours | lighter for dark |
| SOS / Acknowledge | `bg-sos text-sos-fg` | Red `#D92D30` | same red |

`primary-*` is remapped to gray on Graphite pages, so old `primary` classes turn
neutral by themselves. Do not add new `primary-*` colours; use `action` or `gray`.

The sidebar is always dark (`ink-*` tokens). Its active item is a white bar on
the left edge.

**Contrast is tested.** `src/lib/tokens.test.ts` checks the Graphite light and
dark blocks. If you add or change a token, add its pair there.

---

## 4. Type

| Role | Recipe |
|---|---|
| Page title (h1) | `text-2xl font-semibold tracking-tight text-gray-900` (Graphite widens h1 to 112%, like the logo) |
| Section title | `Card title=…` (renders a 15px semibold `h3`) |
| Row text | `text-sm text-gray-900`, the key part `font-medium`, extra parts `text-gray-500` after a ` · ` |
| Meta / small print | `text-xs text-gray-500` |
| Big number | `num text-3xl font-medium text-gray-900` |
| Times, counts, IDs inline | `num` |

The UI font is **Archivo** (self-hosted in `src/assets/fonts/`, latin only).
Numbers use **IBM Plex Mono** through `.num`. Do not import other fonts; a test
allows only these.

Use sentence case. Indonesian is the default language: write the Indonesian
string first, in plain words, then the English one (both in `src/i18n`).

---

## 5. Shape and motion

- Radius: 0. Tailwind's `rounded-*` classes read `--r-*`, which is 0 here, so
  existing code needs no change. Charts read the same variable (`WeeklyChart`).
- **Cut corner:** `.btn-primary` and `.btn-cut` clip the top-right corner at 55°.
  The primary button gets it by itself. Add `btn-cut` only to the Acknowledge
  button. No other element gets a cut.
- **55° is the brand angle.** The Patrol Line nodes are parallelograms
  (`-skew-x-[35deg]`) and the SOS texture runs at the same angle.
- No shadows on cards. Separation comes from hairlines and the paper colour.
- No gradients. The one exception is the SOS block (`.sos-graphite`), and the
  tests allow it only there.
- Motion is short and functional: progress bars ease in, the SOS ring pulses,
  the live dot pulses. Nothing else animates.

---

## 6. Page anatomy

Every Graphite page has the same order, top to bottom:

```
SOS block (global, from the Layout, only when an SOS is open)
Page header: title [+ date or one short subtitle]    [main action]
Notices: ActionStrip lines (setup, permission hints), one line each
"Needs action" list (if the page has exceptions)
Totals: KPI row
Content: cards, tables, charts
```

Lead with what needs action. Totals come after exceptions, details after totals.

### The page pass (what to remove)

When you convert a page, go through it with these questions:

| Look for | Do |
|---|---|
| A greeting, a welcome line, a clock | Remove. |
| A subtitle that repeats the title | Remove. Keep at most one short sentence if the page is not obvious. |
| A sentence under a number ("3 more than yesterday…") | Remove. The label and the number are enough. |
| A two-line notice with an explanation | One line: icon, title, action (`ActionStrip`). Put the explanation on the page the action opens. |
| A row with 3+ lines of meta | One line: `name · detail · detail`, truncate, and the action at the right. |
| A row with several buttons | Keep the one that matters. Turn the others into a link in the meta line or drop them. |
| Two controls that do the same for every row | Move them once into the section header. |
| A filter whose selected state is faint | Use `Segmented` / `Tabs` / `FilterChips` (all have the solid selected state). |

---

## 7. Recipes

Copy these. They are the patterns used on Today and Patrol.

### Page header

```tsx
<div className="mb-4 flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
  <h1 className="text-2xl font-semibold tracking-tight text-gray-900">
    {t('nav.attendance')}{' '}
    <span className="ml-1 text-sm font-normal tracking-normal text-gray-500">{formatDay(today, lang)}</span>
  </h1>
  <Button onClick={openNew}>{t('common.add')}</Button>   {/* the one primary action, cut corner */}
</div>
```

Pages that use `PageHeader` keep it. Give it at most one short `subtitle`.

### One-line notice: `ActionStrip`

```tsx
<ActionStrip
  icon={ListChecks}
  title={<>{t('setup.cardTitle', { site })} <span className="num font-normal text-gray-500">5/6</span></>}
  dismiss={<button type="button" onClick={hide} className={buttonClass('ghost', 'sm')}>{t('push.nudge.dismiss')}</button>}
  action={<Link to={next.to} className={buttonClass('secondary', 'sm')}>{t(next.cta)}</Link>}
/>
```

`ActionStrip` fixes the order (dismiss, then the action at the far right). Do not
build a strip by hand: a test (`ActionStrip.test.tsx`) fails on the old markup.
Use `as="aside"` when it is a hint the user can dismiss.

### "Needs action" list

```tsx
const ROW_ACTION = 'w-24 shrink-0 justify-center'   // one width for the column

<Card title={t('today.needsAction')} flush>
  <ul className="divide-y divide-gray-100">
    {items.map((a) => (
      <li key={a.id} className="flex items-center gap-3 px-5 py-2.5">
        <a.icon className="h-4 w-4 shrink-0 text-danger" strokeWidth={1.5} aria-hidden="true" />
        <p className="min-w-0 flex-1 truncate text-sm text-gray-900">
          <span className="font-medium">{a.title}</span>
          {a.hint && <span className="text-gray-500"> · {a.hint}</span>}
        </p>
        <Link to={a.to} className={buttonClass('secondary', 'sm', ROW_ACTION)}>{a.cta}</Link>
      </li>
    ))}
  </ul>
</Card>
```

The icon colour is the status (`text-danger`, `text-overdue`, `text-warn`) or
`text-gray-600` for neutral work. The button label is one verb: Tinjau, Lihat,
Setujui.

### KPI row

The tiles share their dividers. Each one has a label, a number and, for a ratio,
a hairline bar in ink:

```tsx
<div className="grid grid-cols-2 xl:grid-cols-4 [&>*]:border-b [&>*]:border-r [&>*]:border-gray-200">
  <Link to="/attendance" className="group block px-4 py-3.5 sm:px-5">
    <p className="flex items-center justify-between text-sm font-medium text-gray-600">
      {t('today.kpi.attendance')}
      <ArrowRight className="h-4 w-4 text-gray-400 group-hover:text-gray-700" strokeWidth={1.5} aria-hidden="true" />
    </p>
    <p className="num mt-1 text-3xl font-medium text-gray-900">4/6</p>
    <div className="mt-3 h-1 bg-gray-200"><div className="h-full bg-gray-900" style={{ width: '67%' }} /></div>
  </Link>
  …
</div>
```

No sentence under the number. The arrow says the tile opens a page.

### Compact list rows (people, incidents)

```tsx
<li className="flex items-center gap-3 py-2">
  <Avatar name={g.name} size="sm" />                         {/* neutral tone on Graphite */}
  <p className="min-w-0 flex-1 truncate text-sm font-medium text-gray-900">{g.name}</p>
  <span className="num text-xs text-gray-500">{formatTime(g.clock_in, tz)}</span>
  <StatusBadge status={g.status} />
</li>
```

Incident: `type · location` and a `SeverityBadge`. One line, the status at the end.

### Filters, tabs and segments

Use the shared components. On Graphite they mark the chosen option with a solid
ink fill (`.seg-on`), so they need no extra work:

```tsx
<Toolbar>
  <DateRangeFilter from={from} to={to} tz={tz} onChange={setRange} />
  <Segmented label={t('common.status')} value={status} onChange={setStatus} options={…} />
</Toolbar>
```

A new selectable control must add `seg-on` to its selected item (and
`seg-count` to a count inside it), or use `bg-action text-action-fg`.

### Progress: the Patrol Line

`SegmentedBar` from `pages/patrol/kit.tsx` draws the Patrol Line on Graphite pages:
one parallelogram per checkpoint, done ones solid gray, late / overdue / missed
in their status colour, pending ones outlined on a dashed line, and the next one
due with a strong outline. Use it for any progress made of steps (checkpoints,
shift steps). For a plain ratio, use the hairline bar of the KPI tile.

### Status

`StatusBadge` and `SeverityBadge` stay as they are. On Graphite their dots are
squares because the radius is 0. Do not add new colours: the meaning of each
colour is fixed in [DESIGN.md](DESIGN.md) principle 6.

### Buttons

| Need | Use |
|---|---|
| The one main action of the screen | `<Button>` (primary: ink, cut corner) |
| An action in a row, a strip or a card header | `variant="secondary" size="sm"` (outline) |
| Dismiss, cancel, "later" | `variant="ghost"` |
| Destructive confirm in a dialog | `variant="danger"` |
| Acknowledge an SOS | `variant="danger" className="btn-cut"` (only there) |
| A link that looks like a button | `buttonClass(variant, size, extra)` on `<Link>` |

### The SOS block (do not copy)

`SosBanner` renders it from the Layout on every Graphite page: one red block with
a header (count, sound, desktop alerts, fold) and one row per alert (site, guard,
map link, timer, Acknowledge). It is open on Today and folded on other pages,
and a new SOS always opens it. It is the only red, gradient and textured surface.
Never build another element that looks like it.

### Empty states

Use `EmptyState` with a title, one short sentence and the action that fills it.
In a card with nothing to do, show one line with a check icon
instead of an empty box (`today.allClear`).

---

## 8. Don'ts

- No blue, no new accent colour, no coloured icons that are not a status.
- No rounded corners, pills, shadows or gradients (except the SOS block).
- No second primary button on a screen.
- No greeting, no paragraph under a header, no sentence under a number.
- No hand-made notice strips (use `ActionStrip`), no buttons of different
  widths in one column, no main action on the left of a dismiss.
- No faint selected states. Selected is solid.
- No hex colours or `bg-white` in components. No new fonts.
- No inline scripts or remote images (the CSP blocks them); images go through `lib/media.ts`.

---

## 9. Checklist before a pull request

1. The route is in `GRAPHITE_ROUTES`, and the page pass (section 6) is done.
2. Light and dark both checked; the dark sidebar and the SOS block look right.
3. Every new string is in `src/i18n` in Indonesian and English.
4. `npm run lint && npx tsc --noEmit && npm test && npm run build` in `web/`.
5. `npm run e2e` (axe in both themes, production CSP).
6. Proof in the demo app with the verify skill (`.claude/skills/verify`): open
   the page as each role that can see it and take screenshots in light and dark.
7. A `DECISIONS.md` entry when the page changes behaviour, not only looks.

Tests that guard this style: `tokens.test.ts` (contrast, no gradient except the SOS
block), `flat.test.tsx`, `surfaces.test.ts` (no hex, no `bg-white`),
`typography.test.ts` (fonts), `ActionStrip.test.tsx` (action order),
`SosBanner.test.tsx` (SOS block and fold), `e2e/brand.spec.ts` (wordmark on
Graphite pages).

---

## 10. Prompt for an AI agent

To have an agent convert a page, give it this, with the page filled in:

> Convert `<route>` (`src/pages/<File>.tsx`) to the Graphite style. Read
> `web/GRAPHITE.md` and `web/DESIGN.md` first, and use Today (`src/pages/Dashboard.tsx`)
> and Patrol (`src/pages/patrol/`) as the reference. Add the route to
> `GRAPHITE_ROUTES`. Do the page pass in section 6: remove repeated text, make
> rows one line, one main action, actions at the right with one width per column,
> solid selected states. Use only the recipes in section 7 and the token classes
> in section 3. Keep every feature and every role check. Check light and dark,
> run the checklist in section 9, and show screenshots from the demo app.
