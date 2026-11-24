import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// During development /api is proxied to the Go server; in production the Go
// server serves both the API and this built dist directory on one origin.
export default defineConfig({
  plugins: [vue()],
  server: {
    port: 5173,
    proxy: {
      '/api': { target: 'http://localhost:8080', changeOrigin: true },
    },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
  },
})
