// The states of a view, drawn one way everywhere: a table's own loading line (a spinner where there is no table), the
// error empty state when nothing loaded, an error banner when a send failed or a refresh did over a list on screen, and
// the empty state with a short term as its title, and the step that adds the first item as its button. Each says a
// cause by one term of the list (lib/states.ts) and keeps the server's own text under details.
import { useEffect, useState, type ReactNode, type RefObject } from 'react'
import { Banner, Button, EmptyState, Spinner } from '@nalet/design-system'
import { LOADING_DELAY_MS, causeWord, type Failure, type ListState } from '../lib/states'
import { useHolding } from '../lib/viewstate'
import { words } from '../lib/words'

const W = words.states

/** Nothing loaded, and the read failed: the cause, `try again`, and the server's text under details. */
export function LoadFailed({ failure, onRetry, headingLevel = 3 }: { failure: Failure; onRetry?: () => void; headingLevel?: 2 | 3 }) {
  return (
    <EmptyState
      illustration="error"
      title={causeWord(failure)}
      headingLevel={headingLevel}
      actions={onRetry ? <Button onClick={onRetry}>{W.tryAgain}</Button> : undefined}
      details={failure.detail}
    />
  )
}

/**
 * A send failed, or a refresh did over a list that stays on screen: an error banner with the cause's term and the
 * server's text under details, as the dialogs show their failures. `onRetry` is for a read, `onDismiss` for a send.
 */
export function FailureBanner({ failure, onRetry, onDismiss }: { failure: Failure; onRetry?: () => void; onDismiss?: () => void }) {
  return (
    <Banner
      state="error"
      details={failure.detail}
      onDismiss={onDismiss}
      actions={
        onRetry ? (
          <Button size="sm" variant="ghost" onClick={onRetry}>
            {W.tryAgain}
          </Button>
        ) : undefined
      }
    >
      {causeWord(failure)}
    </Banner>
  )
}

/** Nothing yet: a short term as the title, and the step that adds the first item as its action, where there is one. */
export function NothingYet({ title, action }: { title: string; action?: ReactNode }) {
  return <EmptyState size="sm" illustration="empty" title={title} headingLevel={3} actions={action} />
}

/** A view that has no table, while its first read is under way. */
export function Loading() {
  return (
    <div className="acq__loading">
      <Spinner size={24} />
    </div>
  )
}

/** The loading state of a page, shown only once the read has run past the delay: nothing at first, so a quick read does not flash. */
export function DelayedLoading() {
  const [late, setLate] = useState(false)
  useEffect(() => {
    const t = setTimeout(() => setLate(true), LOADING_DELAY_MS)
    return () => clearTimeout(t)
  }, [])
  return late ? <Loading /> : null
}

/**
 * A list's loading table, in the place of the list while the view is hidden for its place to come back
 * (`useRestorePlace`): the table the view draws while it reads, given as `children`. It stands out of the flow, so the
 * hidden list keeps the layout the place is restored on. Only this draws again when the list is hidden and shown, not the
 * view: it reads from the view's `root` whether the view is hidden.
 */
export function HoldingList({ root, children }: { root: RefObject<HTMLElement | null>; children: ReactNode }) {
  return useHolding(root) ? <div className="acq__holding">{children}</div> : null
}

/** The props a view gives its table for the state it is in: the loading line while nothing has been read, the empty state when the read found nothing. */
export const tableState = (state: ListState, empty: ReactNode) => ({
  loading: state === 'loading',
  empty: state === 'empty' ? empty : undefined,
})
