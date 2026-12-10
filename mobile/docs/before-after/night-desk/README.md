# Night Desk redesign — 3 most-used tablet screens (D-122)

Left: the current app. Right: the same screen in the Night Desk design system
(garda-design). Same data, same buttons, same behaviour.

| Screen | Why it was picked | Tablet | Phone |
|---|---|---|---|
| Lock / PIN | every shift change and every auto-lock | [tablet](tablet_1_lock_pin.png) | [phone](phone_1_lock_pin.png) |
| Home | after every unlock | [tablet](tablet_2_home.png) | [phone](phone_2_home.png) |
| Patrol running | the main job, several rounds per shift | [tablet](tablet_3_patrol_running.png) | [phone](phone_3_patrol_running.png) |

Regenerate: `flutter test screenshots/catalog_shots_test.dart --update-goldens --plain-name "06_home"` (and `05_lock`, `11_patrol`).
