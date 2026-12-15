// What every dialog of the console does when its button is pressed, written
// once and without React so a test can run it: a send goes out once, however
// often the button is pressed; while it runs the dialog is busy; a send that
// threw leaves the dialog open with the server's own text, and a second try is
// possible. The component that shows it is components/ActionDialog.tsx.
import { words } from './words'

export type Sent = 'refused' | 'done' | 'failed'

export interface DialogState {
  /** A send is under way: the button shows it, the fields are off, nothing else may be sent. */
  busy: boolean
  /** The server's or the network's own words of the send that failed last, for under details; null before a send and after a good one. */
  failure: string | null
}

/** What a thrown value says: the error's message, else the value as text. */
export const failureText = (e: unknown): string => String((e as Error)?.message || e)

/** Why a magnet link cannot be sent, as one word of the list; null where it can. The only rule is that something is typed. */
export const magnetProblem = (value: string): string | null => (value.trim() ? null : words.dialog.empty)

export class DialogRun {
  private state: DialogState = { busy: false, failure: null }
  private readonly listeners = new Set<() => void>()

  /** The state as it is now; the same object until it changes (for useSyncExternalStore). */
  snapshot = (): DialogState => this.state

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener)
    return () => {
      this.listeners.delete(listener)
    }
  }

  private set(state: DialogState): void {
    this.state = state
    this.listeners.forEach((l) => l())
  }

  /**
   * Run a send: refused, and run never called, while one is under way. A send
   * that resolves is done; one that throws is failed, and its text is kept for
   * the dialog to show.
   */
  async confirm(run: () => Promise<unknown>): Promise<Sent> {
    if (this.state.busy) return 'refused'
    this.set({ busy: true, failure: null })
    try {
      await run()
      this.set({ busy: false, failure: null })
      return 'done'
    } catch (e) {
      this.set({ busy: false, failure: failureText(e) })
      return 'failed'
    }
  }
}
