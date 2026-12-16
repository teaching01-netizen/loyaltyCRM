import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'

// The Go binary serves the build from ../webui/dist, so one origin serves the
// app and the API: no CORS, no preflight, and the session cookie is a cookie.
export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: {
    port: 5173,
    proxy: {
      '/api': 'http://localhost:8080',
      '/healthz': 'http://localhost:8080',
      '/readyz': 'http://localhost:8080',
      '/media': 'http://localhost:8080',
    },
  },
  build: {
    outDir: '../webui/dist',
    emptyOutDir: true,
    sourcemap: false,
    rollupOptions: {
      output: {
        // Vendor split for cache stability, not size: react/query/radix
        // change only on dependency upgrades, so app deploys stop
        // busting their hashes. First-paint cost is unchanged and still
        // guarded -- scripts/check-bundle.mjs budgets the preload total
        // (entry + these vendor files), not just the entry chunk.
        manualChunks(id) {
          if (id.includes('node_modules/@tanstack/react-query')) return 'vendor-query'
          if (id.includes('node_modules/@radix-ui/')) return 'vendor-radix'
          // motion is deliberately NOT manual: nothing in the entry graph
          // imports it any more, so Rollup keeps it in the lazy chunks
          // (checkin / bag panels) instead of initial preloads. Forcing a
          // vendor-motion chunk created a facade preload edge from entry.
          if (
            id.includes('node_modules/react-dom/') ||
            id.includes('node_modules/react/') ||
            id.includes('node_modules/scheduler/')
          ) {
            return 'vendor-react'
          }
          return undefined
        },
      },
    },
  },
})
