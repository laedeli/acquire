// What a grab came to when it did not queue everything: a banner with a short title and its facts (queued, skipped,
// not sent, then one for each reason a target was left out). The same for a title's page and for the missing view.
import { Banner, Facts, formatCount } from '@nalet/design-system'
import type { GrabNotice } from '../lib/tracked'
import { words } from '../lib/words'

export function GrabBanner({ notice, onDismiss }: { notice: Extract<GrabNotice, { kind: 'banner' }>; onDismiss: () => void }) {
  return (
    <Banner state={notice.state} details={notice.details || undefined} onDismiss={onDismiss}>
      <span>{notice.title}</span>
      <Facts
        aria-label={words.titlePage.grabOutcome.label}
        items={notice.facts.map((f) => ({ id: f.id, name: f.name, value: <>{formatCount(f.value)}</> }))}
        columns={3}
      />
    </Banner>
  )
}
