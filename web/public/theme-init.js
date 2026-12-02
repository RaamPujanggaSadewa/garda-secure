// Runs before first paint (loaded synchronously in <head>, like config.js): sets the
// theme class so a dark viewer never sees a light flash. Keep in sync with src/lib/theme.ts.
;(function () {
  var dark = false
  try {
    var v = window.localStorage.getItem('sp.theme')
    dark = v === 'dark' || (v !== 'light' && !!window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches)
  } catch (e) {
    try {
      dark = !!window.matchMedia('(prefers-color-scheme: dark)').matches
    } catch (e2) {
      dark = false
    }
  }
  var root = document.documentElement
  if (dark) root.classList.add('dark')
  root.style.colorScheme = dark ? 'dark' : 'light'
})()
