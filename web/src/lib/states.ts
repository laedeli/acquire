// What a view says when a read or a send fails: one term of a fixed list by cause, and the server's own text for under
// "details". Written once, without React, so a test can run it. The components that show it are in
// components/States.tsx.
import { ApiError } from './api'
import { failureText } from './dialog'
import { words } from './words'

export type Cause = keyof typeof words.states.cause

/** A failure as a view keeps it: its cause, and the server's or the network's own text. */
export interface Failure {
  cause: Cause
  detail: string
}

/** The cause of a failure, by the status the server answered with; a send that never got an answer is unreachable. */
export function causeOf(e: unknown): Cause {
  if (e instanceof ApiError) {
    if (e.status === 401) return 'signedOut'
    if (e.status === 403) return 'notAllowed'
    if (e.status === 404) return 'notFound'
    if (e.status >= 500) return 'serverError'
    return 'failed'
  }
  // fetch rejects with a TypeError where the network gave no answer
  if (e instanceof TypeError) return 'unreachable'
  return 'failed'
}

/** What a thrown value comes to: its cause and its own text. */
export const failureOf = (e: unknown): Failure => ({ cause: causeOf(e), detail: failureText(e) })

/** The one term of the list a failure is called. */
export const causeWord = (f: Failure): string => words.states.cause[f.cause]

/**
 * Why a title's page could not be read, as a failure. A tracked title's page knows only that it is not there or that the
 * read failed. A discovery page also knows its source: not set up (503) is switched off, not answering (502) is unreachable.
 */
export function titleFailure(e: unknown, tracked: boolean): Failure {
  const failure = failureOf(e)
  if (tracked || !(e instanceof ApiError)) return failure
  if (e.status === 503) return { ...failure, cause: 'switchedOff' }
  if (e.status === 502) return { ...failure, cause: 'unreachable' }
  return failure
}

/** How long a read runs before its loading state is shown, in milliseconds: a fast read shows none. */
export const LOADING_DELAY_MS = 400

/** Where a list that is loaded and refreshed stands: nothing read yet, what the last read failed with, and what is shown. */
export interface Load {
  /** A read has succeeded at least once. */
  loaded: boolean
  /** The last read failed; null after a good one. */
  failure: Failure | null
}

export const LOADING: Load = { loaded: false, failure: null }

/** A list read once, without a failure since. */
export const READ: Load = { loaded: true, failure: null }

/** The state after a read: a good one clears the failure, a failed one keeps `loaded` as it was. */
export const afterRead = (prev: Load, failure: Failure | null): Load => (failure ? { loaded: prev.loaded, failure } : { loaded: true, failure: null })

/** What a list view draws: its loading line, the error with nothing loaded, the empty state, or its data. */
export type ListState = 'loading' | 'failed' | 'empty' | 'data'

export function listState(load: Load, count: number): ListState {
  if (count > 0) return 'data'
  if (!load.loaded) return load.failure ? 'failed' : 'loading'
  return 'empty'
}
