// SetupBanner: what still stands between this install and a working grab.
//
// It reads the same checklist the platform shows next to the addon, so the
// console and the portal never disagree about whether acquire is usable. Only
// admins see it — they are the ones who can act on it.
//
// It is the design system's warning Banner: a status ("setup incomplete"), its
// facts (missing: the parts that are not set up), and `configure`, which opens
// the first part that has a view. What the platform says of each part is the
// server's own text, so it stands under details.
import { useEffect, useRef, useState } from 'react'
import { Banner, Button, Facts } from '@nalet/design-system'
import type { Api, SetupSection, SetupStatus } from '../lib/api'
import { words } from '../lib/words'

const W = words.setup

/** Which view of the console edits each checklist section. */
export const SETUP_TARGET: Record<string, string> = {
  sources: 'indexers',
  clients: 'clients',
  'grab-policy': 'settings',
}

const partName = (key: string) => (W.parts as Record<string, string>)[key] ?? key

/** The sections that are not ready, from a setup status; none for a ready one. */
export const openSections = (setup: SetupStatus | null): SetupSection[] =>
  setup && setup.state !== 'ready' ? setup.sections.filter((s) => s.state !== 'ready') : []

/** The setup views (by their address) whose section is not ready, each with that section's state: the side navigation marks them. */
export const viewsNeedingSetup = (setup: SetupStatus | null): Map<string, SetupSection['state']> =>
  new Map(openSections(setup).flatMap((s): [string, SetupSection['state']][] => (SETUP_TARGET[s.key] ? [[SETUP_TARGET[s.key], s.state]] : [])))

/** What a screen reader says after the name of a setup view the navigation marks: the state's own word. */
export const markWord = (state: SetupSection['state']): string => (state === 'degraded' ? W.names.degraded : W.needsSetup)

/**
 * The facts of the banner. Where every open part works only in part, the status says it already, and the one fact
 * names the parts; where a part is missing, the parts are told apart by what is the matter with them. A name with no
 * part is left out.
 */
export function setupFacts(open: SetupSection[], status: SetupStatus['state'] = 'needs-setup'): { id: string; name: string; value: string }[] {
  const by = (state: SetupSection['state']) => open.filter((s) => s.state === state).map((s) => partName(s.key)).join(', ')
  if (status === 'degraded') return [{ id: 'parts', name: W.names.parts, value: by('degraded') }].filter((f) => f.value)
  return [
    { id: 'missing', name: W.names.missing, value: by('needs-setup') },
    { id: 'degraded', name: W.names.degraded, value: by('degraded') },
  ].filter((f) => f.value)
}

/**
 * The setup status. It is read where the banner used to read it, when the person is an admin and a view that shows the
 * banner is entered (`banner`), and again when `again` changes, which the console counts up when an action in a setup
 * view succeeded: a part set up there is not marked after. Not at every view change. Null until it is read, where it
 * cannot be, and for anyone who is not an admin (nothing is read for them).
 */
export function useSetup(api: Api, admin: boolean, banner: boolean, again: number): SetupStatus | null {
  const [setup, setSetup] = useState<SetupStatus | null>(null)
  const latest = useRef(api)
  latest.current = api
  const seen = useRef(0)

  useEffect(() => {
    // read on entering a view with the banner, and when a change in a setup view was counted; not on leaving one
    const changed = again !== seen.current
    seen.current = again
    if (!admin || !(banner || changed)) return
    let live = true
    latest.current
      .setup()
      .then((s) => live && setSetup(s))
      .catch(() => live && setSetup(null))
    return () => {
      live = false
    }
  }, [admin, banner, again]) // eslint-disable-line react-hooks/exhaustive-deps

  return admin ? setup : null
}

export function SetupBanner({ setup, onNavigate }: { setup: SetupStatus | null; onNavigate: (view: string) => void }) {
  if (!setup || setup.state === 'ready') return null
  const open = openSections(setup)
  const first = open.find((s) => SETUP_TARGET[s.key])

  return (
    <div className="acq__setup">
      <Banner
        state="warning"
        live="polite"
        actions={
          first && (
            <Button size="sm" variant="ghost" onClick={() => onNavigate(SETUP_TARGET[first.key])}>
              {W.configure}
            </Button>
          )
        }
        details={
          // Summaries are plain text from the API; React escapes them.
          <Facts items={open.map((s) => ({ id: s.key, name: partName(s.key), value: s.summary }))} aria-label={W.summary} />
        }
      >
        {setup.state === 'needs-setup' ? W.needs : W.degraded}
        <Facts items={setupFacts(open, setup.state)} aria-label={setup.state === 'needs-setup' ? W.needs : W.degraded} />
      </Banner>
    </div>
  )
}
