// A settings section as a form: its footer stands at the end, with the signal that something is unsaved, `cancel` as a
// quiet button and `save changes` as the one emphasized button. While the section holds an unsaved change the form
// carries `data-unsaved` and its footer stays in view at the bottom; a clean section's footer stands at its end. While any section holds an unsaved change, leaving the page asks first (the browser's own question).
import { useEffect, useRef, type FormEvent, type ReactNode } from 'react'
import { Button, Text, toast } from '@nalet/design-system'
import { words } from '../lib/words'

const W = words.settings

/** The forms that hold an unsaved change right now, and the one listener that asks before the page is left. */
const unsaved = new Set<symbol>()
function askBeforeLeaving(e: BeforeUnloadEvent) {
  if (unsaved.size === 0) return
  e.preventDefault()
  e.returnValue = ''
}

/** Registers a form as unsaved while `dirty` is true; the page's leave question is asked while any form is. */
export function useUnsavedGuard(dirty: boolean) {
  const key = useRef(Symbol('form'))
  useEffect(() => {
    const k = key.current
    if (!dirty) return
    unsaved.add(k)
    window.addEventListener('beforeunload', askBeforeLeaving)
    return () => {
      unsaved.delete(k)
      if (unsaved.size === 0) window.removeEventListener('beforeunload', askBeforeLeaving)
    }
  }, [dirty])
}

/** Whether the draft differs from the saved values; a value typed back to the saved one is the same again. */
export function differs(draft: unknown, saved: unknown): boolean {
  return JSON.stringify(draft) !== JSON.stringify(saved)
}

/** The toast after a save, replaced by the next one instead of stacking. */
export const savedToast = () => toast(W.saved, { state: 'success', id: 'settings-saved' })

/**
 * The form: `children` are the section's head, its failure banner and its fields; the footer follows them. A save of a
 * form without changes sends nothing and says so; Enter in a field presses `save changes`.
 */
export function SettingsForm({
  dirty,
  saving,
  onSave,
  onCancel,
  children,
}: {
  dirty: boolean
  saving: boolean
  onSave: () => void
  onCancel: () => void
  children: ReactNode
}) {
  useUnsavedGuard(dirty)
  const submit = (e: FormEvent) => {
    // a dialog opened from the form lies under it in the tree: its own submit is not the form's
    if (e.target !== e.currentTarget) return
    e.preventDefault()
    if (saving) return
    if (!dirty) {
      toast(W.noChanges, { state: 'neutral', id: 'settings-saved' })
      return
    }
    onSave()
  }
  return (
    <form className="acq__settings" noValidate data-unsaved={dirty ? '' : undefined} onSubmit={submit}>
      {children}
      <div className="acq__settings-foot">
        <div className="acq__settings-signal" role="status">
          {dirty && <Text variant="muted">{W.unsaved}</Text>}
        </div>
        <Button variant="ghost" onClick={onCancel}>
          {W.cancel}
        </Button>
        <Button variant="primary" type="submit" loading={saving}>
          {W.saveChanges}
        </Button>
      </div>
    </form>
  )
}
