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
    },
  },
  build: {
    outDir: '../webui/dist',
    emptyOutDir: true,
    sourcemap: false,
  },
})
