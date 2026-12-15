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
import { useEffect, useState } from 'react'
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

/** The setup views (by their address) whose section is not ready: the side navigation marks them. */
export const viewsNeedingSetup = (setup: SetupStatus | null): Set<string> =>
  new Set(openSections(setup).flatMap((s) => (SETUP_TARGET[s.key] ? [SETUP_TARGET[s.key]] : [])))

/** The facts of the banner: the parts missing, and the parts that work only in part; a name with no part is left out. */
export function setupFacts(open: SetupSection[]): { id: string; name: string; value: string }[] {
  const by = (state: SetupSection['state']) => open.filter((s) => s.state === state).map((s) => partName(s.key)).join(', ')
  return [
    { id: 'missing', name: W.names.missing, value: by('needs-setup') },
    { id: 'degraded', name: W.names.degraded, value: by('degraded') },
  ].filter((f) => f.value)
}

/** The setup status, read while the person is an admin and again whenever the view changes (`at`), so a part set up in its view is not marked after; null until it is read and where it cannot be. */
export function useSetup(api: Api, admin: boolean, at?: string | null): SetupStatus | null {
  const [setup, setSetup] = useState<SetupStatus | null>(null)

  useEffect(() => {
    if (!admin) return
    let live = true
    api
      .setup()
      .then((s) => live && setSetup(s))
      .catch(() => live && setSetup(null))
    return () => {
      live = false
    }
  }, [api, admin, at])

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
          <Facts items={open.map((s) => ({ id: s.key, name: partName(s.key), value: s.summary }))} aria-label={W.needs} />
        }
      >
        {setup.state === 'needs-setup' ? W.needs : W.degraded}
        <Facts items={setupFacts(open)} aria-label={setup.state === 'needs-setup' ? W.needs : W.degraded} />
      </Banner>
    </div>
  )
}
