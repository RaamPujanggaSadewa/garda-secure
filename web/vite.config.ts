import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import path from 'path'

/**
 * Same Content-Security-Policy as nginx-security-headers.conf (WEB-2), used
 * by `vite preview` so the e2e smoke tests catch inline scripts, eval or
 * foreign origins. (The MinIO img-src origin is not needed in demo mode.)
 */
const PREVIEW_CSP =
  "default-src 'self'; img-src 'self' data: blob:; connect-src 'self'; script-src 'self'; worker-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self'; frame-src 'self'; frame-ancestors 'self'; base-uri 'self'; form-action 'self'; object-src 'none'"

/** Matches the modules of these packages, with either path separator. */
const packages = (...names: string[]) =>
  new RegExp(`[\\\\/]node_modules[\\\\/](${names.join('|').replace(/\//g, '[\\\\/]')})[\\\\/]`)

export default defineConfig({
  plugins: [react()],
  resolve: {
    alias: {
      '@': path.resolve(import.meta.dirname, './src'),
    },
  },
  build: {
    // The floor Vite 7 built for. Vite 8's default is higher (Safari 16.4), and
    // CSS for it uses media query ranges that older Safari ignores (D-095).
    target: ['chrome107', 'edge107', 'firefox104', 'safari16', 'ios16'],
    rolldownOptions: {
      output: {
        // A group takes the matched packages and their dependencies; where
        // two groups want a module, the higher priority wins.
        codeSplitting: {
          groups: [
            { name: 'react', test: packages('react', 'react-dom', 'react-router', 'react-router-dom', '@tanstack/react-query'), priority: 3 },
            { name: 'charts', test: packages('recharts'), priority: 2 },
            { name: 'vendor', test: packages('axios', 'keycloak-js', 'lucide-react', 'qrcode'), priority: 1 },
          ],
        },
      },
    },
  },
  preview: {
    headers: { 'Content-Security-Policy': PREVIEW_CSP },
  },
  server: {
    proxy: {
      '/api': {
        target: 'http://localhost:8080',
        changeOrigin: true,
      },
      '/auth': {
        target: 'http://localhost:8081',
        changeOrigin: true,
      },
    },
  },
})
