// A wait for what a test needs, not for a time: it polls the condition (each poll inside act, so the view's own updates
// run) and returns as soon as it holds. On a busy machine it waits as long as the machine needs, within the test's own
// limit; on an idle one it takes the few milliseconds the view needs. It is for waiting FOR something; a test that says
// nothing happens within a time still waits that time.
import { act } from 'react'

export async function until(condition: () => unknown, what = 'the condition', limitMs = 20000): Promise<void> {
  const end = Date.now() + limitMs
  while (!condition()) {
    if (Date.now() > end) throw new Error(`until: ${what} did not hold within ${limitMs} ms`)
    await act(async () => void (await new Promise((r) => setTimeout(r, 10))))
  }
}
