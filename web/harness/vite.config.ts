import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// The harness: plain pages (no federation) that render the console on made-up
// data, for screenshots and design review: one view alone (index.html), and
// the whole console in a page that stands in for the portal shell's
// (shell.html). Run from web/:
//   npm run harness   ->  http://127.0.0.1:5199/  and  /shell.html
export default defineConfig({
  root: 'harness',
  plugins: [react()],
  server: { host: '127.0.0.1', port: 5199, strictPort: true },
})
