// Requests: what was asked for, what it is doing now, and what an admin can do
// about it. A downloading request shows its live bar inline, so you do not have
// to cross-reference the downloads view.
//
// A request for a series follows it: the row says how much of it the library
// holds and what comes next, and its episodes are grabbed one by one — on
// their own, or from the missing view —, never the series as a whole. A
// request for a movie waits for the movie to come out, and its grab is the
// movie's. A request from someone who is not an admin may await an admin's
// approval: its title is followed meanwhile, nothing of it searched or
// grabbed on its own, and an admin approves or declines it here. An admin
// sees who asked for each request, by name, and where one handed over on
// someone's behalf came from.
import { useState } from 'react'
import { Button, Table, Text, type TableColumn } from '@nalet/design-system'
import { Check, Download as DownloadIcon, Link2, Search, Trash2, X } from 'lucide-react'
import type { Api, Download, Wanted } from '../lib/api'
import { ProgressBar, StatusBadge, TelemetryLine, TitleLink } from '../components/Bits'
import { ReleasePicker } from '../components/ReleasePicker'
import { ago, requestedLine } from '../lib/format'

/** A request that follows a series: grabbed episode by episode, never as a whole. */
const followsSeries = (w: Wanted) => w.progress?.kind === 'series'

/**
 * What a request that follows its title says of how it is grabbed: on its own
 * as the server says (autoGrab: the search and grab settings, the request
 * approved, a title whose releases acquire can tell, a movie dated to watch at
 * home — and of a series, autoGrabAired: its episodes aired already too, not
 * only new ones), else by whom and where — an admin, on this row once the
 * movie is out, or in the missing view. The row's buttons are an admin's, and
 * there only while the movie is pending or failed; an approval or a decline
 * is made on the request as the row shows it.
 */
function onItsOwn(w: Wanted, admin: boolean): string {
  const p = w.progress
  if (!p || w.status === 'fulfilled' || w.approval === 'declined') return ''
  if (w.approval === 'awaiting') return admin ? 'approve it, or decline it' : 'an admin approves or declines it'
  if (p.kind === 'series') {
    if (w.autoGrab && w.autoGrabAired) return 'its episodes are grabbed on their own as releases turn up — the ones aired already, and each new one after it airs'
    if (w.autoGrab)
      return admin
        ? 'new episodes are grabbed on their own after they air, as releases turn up; the earlier ones from the missing view'
        : 'new episodes are grabbed on their own after they air, as releases turn up; an admin grabs the earlier ones in the missing view'
    const who = admin ? 'its episodes are grabbed from the missing view' : 'an admin grabs its episodes in the missing view'
    return p.handsOff ? who : who + ' — grabbing on its own is off in settings'
  }
  const guessed = p.movie?.releaseKind === 'theatrical'
  const here = admin ? 'grab it here or in the missing view' : 'an admin grabs it'
  if (w.status === 'waiting') {
    if (guessed) return 'not grabbed on its own while TMDB dates it in cinemas only; once it is searched, ' + here
    return w.autoGrab
      ? 'grabbed on its own once it is out and a release turns up'
      : 'once it is out, ' + here + ' — grabbing on its own is off in settings'
  }
  if (w.status === 'pending' || w.status === 'failed') {
    if (guessed) return 'not grabbed on its own while TMDB dates it in cinemas only: ' + here
    return w.autoGrab ? 'grabbed on its own once a release turns up' : here + ' — grabbing on its own is off in settings'
  }
  return ''
}

export function Requests({
  api,
  rows,
  downloads,
  admin,
  autoGrab,
  refresh,
}: {
  api: Api
  rows: Wanted[]
  downloads: Download[]
  admin: boolean
  autoGrab: boolean
  refresh: () => void
}) {
  const [busy, setBusy] = useState('')
  const [picking, setPicking] = useState<Wanted | null>(null)
  const [error, setError] = useState('')

  // A followed movie downloads as its target's grab: the download names the grab.
  const activeFor = (w: Wanted) =>
    downloads.find(
      (d) =>
        (d.wantedId === w.id || (!!w.progress?.movie?.grabId && d.wantedId === w.progress.movie.grabId)) &&
        (d.state === 'downloading' || d.state === 'queued'),
    )

  async function act(id: string, fn: () => Promise<unknown>) {
    setBusy(id)
    setError('')
    try {
      await fn()
      refresh()
    } catch (e) {
      setError(String((e as Error).message || e))
    } finally {
      setBusy('')
    }
  }

  const columns: TableColumn<Wanted>[] = [
    {
      key: 'title',
      header: 'title',
      render: (w) => (
        <div>
          <span className="acq__mono">{w.titleId ? <TitleLink id={w.titleId}>{w.title}</TitleLink> : w.title}</span>{' '}
          <Text variant="muted" as="span">
            {w.year || ''}
          </Text>
          {/* who asked, by name, is an admin's to see */}
          <div className="acq__sub">
            {admin ? requestedLine(w.requestedAt, w.requestedByName, w.requestedVia) : `requested ${ago(w.requestedAt)}`}
          </div>
        </div>
      ),
    },
    { key: 'status', header: 'status', render: (w) => <StatusBadge status={w.status} /> },
    {
      key: 'detail',
      header: 'detail',
      render: (w) => {
        const d = activeFor(w)
        const p = w.progress
        const own = onItsOwn(w, admin)
        return (
          <div>
            <Text variant="muted" as="div">
              {w.detail}
            </Text>
            {p?.kind === 'series' && p.episodes > 0 && <ProgressBar value={Math.round((p.held / p.episodes) * 100)} />}
            {d && (
              <>
                <ProgressBar value={d.progressPct} />
                <TelemetryLine d={d} />
              </>
            )}
            {own && <div className="acq__sub">{own}</div>}
          </div>
        )
      },
    },
    {
      key: 'id',
      header: '',
      align: 'right',
      render: (w) => {
        if (!admin) return null
        const grabbable = (w.status === 'pending' || w.status === 'failed') && !followsSeries(w)
        return (
          <div className="acq__actions">
            {(w.approval === 'awaiting' || w.approval === 'declined') && (
              <Button
                size="sm"
                variant="primary"
                loading={busy === w.id + ':approve'}
                leading={<Check size={14} />}
                onClick={() => void act(w.id + ':approve', () => api.approve(w.id, w.approval))}
              >
                approve
              </Button>
            )}
            {w.approval === 'awaiting' && (
              <Button
                size="sm"
                variant="ghost"
                loading={busy === w.id + ':decline'}
                leading={<X size={14} />}
                onClick={() => void act(w.id + ':decline', () => api.decline(w.id, w.approval))}
              >
                decline
              </Button>
            )}
            {grabbable && autoGrab && (
              <>
                <Button
                  size="sm"
                  variant="primary"
                  loading={busy === w.id}
                  leading={<DownloadIcon size={14} />}
                  onClick={() => void act(w.id, () => api.autograb(w.id))}
                >
                  find &amp; grab
                </Button>
                <Button
                  size="sm"
                  leading={<Search size={14} />}
                  onClick={() => setPicking(w)}
                >
                  releases
                </Button>
              </>
            )}
            {grabbable && (
              <Button
                size="sm"
                variant="ghost"
                leading={<Link2 size={14} />}
                onClick={() => {
                  const src = window.prompt('magnet or .torrent URL')
                  if (src) void act(w.id, () => api.grabMagnet(w.id, src))
                }}
              >
                magnet
              </Button>
            )}
            <Button
              size="sm"
              variant="ghost"
              leading={<Trash2 size={14} />}
              onClick={() => {
                if (window.confirm(`Remove the request for ${w.title}?`))
                  void act(w.id, () => api.remove(w.id))
              }}
            >
              remove
            </Button>
          </div>
        )
      },
    },
  ]

  return (
    <>
      {error && <Text variant="muted">{error}</Text>}
      <Table
        columns={columns}
        rows={rows}
        rowKey={(w) => w.id}
        empty={<Text variant="muted">nothing requested yet.</Text>}
      />
      {picking && (
        <ReleasePicker
          title={`${picking.title}${picking.year ? ` (${picking.year})` : ''}`}
          load={() => api.releases(picking.id)}
          pick={(c) => api.pick(picking.id, c)}
          onClose={() => setPicking(null)}
          onGrabbed={refresh}
        />
      )}
    </>
  )
}
