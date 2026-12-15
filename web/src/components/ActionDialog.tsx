// ActionDialog: the one dialog of the console. A title that is the action and
// the thing, facts as a name and a value, `cancel`, and one button with the
// verb (danger where it deletes). Its send goes out once, however often the
// button is pressed or Enter is typed in a field (lib/dialog.ts); while it
// runs the button shows it and the fields are off; a send that failed leaves
// the dialog open with one status word and the server's own text under
// details. The design system's Modal holds the focus inside, closes on Esc and
// gives the focus back to what opened it.
import { useEffect, useId, useRef, useState, useSyncExternalStore, type ReactNode } from 'react'
import { Banner, Button, Facts, Modal } from '@nalet/design-system'
import { DialogRun } from '../lib/dialog'
import { words } from '../lib/words'

const W = words.dialog

export interface DialogFact {
  id: string
  name: string
  value: ReactNode
}

export function ActionDialog({
  title,
  facts,
  verb,
  danger = false,
  onClose,
  onConfirm,
  check,
  field,
}: {
  title: string
  facts: DialogFact[]
  verb: string
  danger?: boolean
  /** The dialog is left: cancel, Esc, the backdrop, or a send that was done. */
  onClose: () => void
  /** The send; it throws where it failed, and what it throws is shown under details. What follows a good send (a toast, a list read again) belongs here. */
  onConfirm: () => Promise<unknown>
  /** Called before a send; false keeps the dialog as it is (the field shows why). */
  check?: () => boolean
  /** A field of the dialog; it is told when a send is under way, to switch itself off. */
  field?: (busy: boolean) => ReactNode
}) {
  const [run] = useState(() => new DialogRun())
  const { busy, failure } = useSyncExternalStore(run.subscribe, run.snapshot)
  const id = useId()
  const body = useRef<HTMLFormElement>(null)
  const failed = useRef<HTMLDivElement>(null)

  // a field takes the focus when the dialog opens; the design system's own first stop would be its close button
  useEffect(() => {
    const frame = requestAnimationFrame(() => body.current?.querySelector<HTMLElement>('input:not([disabled]), textarea:not([disabled])')?.focus())
    return () => cancelAnimationFrame(frame)
  }, [])

  // a pressed button that switches itself off drops the focus to the page: it stays in the dialog
  useEffect(() => {
    if (!busy) return
    const frame = requestAnimationFrame(() => {
      const on = document.activeElement
      if (on === document.body || (on instanceof HTMLButtonElement && on.disabled)) body.current?.closest<HTMLElement>('[role="dialog"]')?.focus()
    })
    return () => cancelAnimationFrame(frame)
  }, [busy])

  // a failure takes the focus, so it is read and the button can be pressed again
  useEffect(() => {
    if (failure) failed.current?.focus()
  }, [failure])

  async function confirm() {
    if (check && !check()) return
    if ((await run.confirm(onConfirm)) === 'done') onClose()
  }

  return (
    <Modal
      open
      title={title}
      // a dialog is not left while its send runs: its failure would have nowhere to show
      onClose={() => {
        if (!run.snapshot().busy) onClose()
      }}
      footer={
        <>
          <Button onClick={onClose} disabled={busy}>
            {W.cancel}
          </Button>
          <Button type="submit" form={id} variant={danger ? 'danger' : 'primary'} loading={busy}>
            {verb}
          </Button>
        </>
      }
    >
      <form
        id={id}
        ref={body}
        noValidate
        onSubmit={(e) => {
          e.preventDefault()
          void confirm()
        }}
      >
        <Facts items={facts} aria-label={title} />
        {field && <div className="acq__dialog-field">{field(busy)}</div>}
        {failure && (
          <div ref={failed} tabIndex={-1} className="acq__dialog-failure">
            <Banner state="error" details={failure} defaultDetailsOpen>
              {W.failed}
            </Banner>
          </div>
        )}
      </form>
    </Modal>
  )
}
