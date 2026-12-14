import { defineConfig } from 'vitest/config'
import react from '@vitejs/plugin-react'

// The console's tests: the logic of its views and what they draw, in node
// (react-dom/server), without the federation the build adds.
export default defineConfig({
  plugins: [react()],
  test: { include: ['src/**/*.test.{ts,tsx}'], environment: 'node' },
})
