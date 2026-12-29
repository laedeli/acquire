// Pick a version: what OpenSubtitles.com has for one title in one language,
// in the order an automatic choice ranks it — a subtitle made for this very
// file first, then one made for a release of its name, then by downloads and
// rating — and a person takes one. A search costs no download; taking one
// does, from the account's own downloads, at once.
//
// Each row is its release's name, with how it fits ("file", "release",
// "title only"), its downloads and rating,
// and the quiet flags that say more: AI for a machine translation, hearing
// impaired, Traditional. One that can't fit a single file — in parts, made
// for another title — says so and can't be taken; a machine translation can,
// by a person. How the search was made is under details.
import { fill } from '../lib/fill'
import { useEffect, useRef, useState } from 'react'
import { Badge, Banner, Button, DataTable, Facts, KeepCase, Modal, NumberCell, Text, formatCount, type DataTableColumn, type Fact } from '@nalet/design-system'
import { ApiError, type Api, type SubtitleCandidate, type SubtitleItem, type SubtitleSearch } from '../lib/api'
import { fitWord } from '../lib/format'
import { words } from '../lib/words'
import { Empty } from './Bits'
import { Loading } from './States'

const W = words.subtitlePicker
const S = words.subtitles

/**
 * The table widths (px) at and below which the dialog's list of versions moves its low columns (language, source), and then
 * its medium ones (fit, downloads, rating), under the row. Measured in a production build of the harness's stand-in shell,
 * inside the dialog, on the widest value each column can show (the stand-in's `?candidates=wide`: a version name that wraps
 * with its four badges and the line that says why it cannot be taken, the longest language name, a source of twenty
 * letters, each fit word, six digits of downloads, the highest rating, the button): the table needs 804.5 px to show every
 * column, and 471.3 for the version, fit, downloads, rating and the button (a box of 480 or less is narrow: the cells give
 * up half their side padding). Each fold width is the widest box that still folds. The dialog is 980 px wide at most, which
 * gives the table 944 px: every column is in the row there.
 */
export const SUBTITLE_PICKER_POPIN = { low: 804, medium: 471 } as const

/** Why a person can't take a candidate, in a few words: what can't fit the one file; "" when they can. */
function unusable(c: SubtitleCandidate): string {
  const why = c.excluded ?? ''
  if (!why || why === 'machine-translated' || why === 'AI-translated') return ''
  const parts = /^in (\d+) files$/.exec(why)
  if (parts) return fill(W.comesInParts, { n: parts[1] })
  if (why === 'foreign parts only') return W.foreignPartsOnly
  return why
}

const LANGUAGE: Record<string, string> = W.languages

function languageName(c: SubtitleCandidate, fallback: string): string {
  return LANGUAGE[c.tag] ?? fallback
}

const FIT_TONE = { file: 'green', release: 'blue', unknown: 'amber' } as const

export function SubtitlePicker({
  api,
  row,
  name,
  source: sourceName,
  onClose,
  onPicked,
  onAnew,
}: {
  api: Api
  row: SubtitleItem
  /** The row as people name it: "The Quiet Orchard · S01E08 · German". */
  name: string
  /** The subtitle source's name, as the data gives it (the search's own once it answers). */
  source: string
  onClose: () => void
  onPicked: () => void
  /** A pick was refused because the title is matched to another film since the search. */
  onAnew?: () => void
}) {
  const [result, setResult] = useState<SubtitleSearch | null>(null)
  const [error, setError] = useState('')
  const [anew, setAnew] = useState(false)
  const [taking, setTaking] = useState(0)
  const live = useRef(true)

  function search() {
    setAnew(false)
    api
      .subtitleSearch(row.itemId, row.language)
      .then((r) => live.current && setResult(r))
      .catch((e) => live.current && setError(String((e as Error).message || e)))
  }

  useEffect(() => {
    live.current = true
    search()
    return () => {
      live.current = false
    }
    // the search runs once, when the picker opens
  }, [])

  async function take(c: SubtitleCandidate) {
    setTaking(c.fileId)
    setError('')
    try {
      await api.pickSubtitle(row.itemId, row.language, c, result?.ids)
      onPicked()
      onClose()
    } catch (e) {
      if (e instanceof ApiError && e.code === 'matched-anew') {
        // the list is the old film's
        setResult(null)
        setAnew(true)
        onAnew?.()
      } else {
        setError(String((e as Error).message || e))
      }
    } finally {
      setTaking(0)
    }
  }

  const quota = result?.quota
  const source = result?.source || sourceName
  // the one number the header shows too: what the account has left today, which a pick takes from
  const left = result?.left ?? null
  const noneLeft = left != null && left <= 0

  const columns: DataTableColumn<SubtitleCandidate>[] = [
    {
      id: 'release',
      header: S.columns.version,
      importance: 'high',
      sortable: false,
      cell: (c) => (
        <div>
          <div className="acq__mono">
            {c.release || c.fileName}{' '}
            {(c.aiTranslated || c.machineTranslated) && (
              <Badge tone="neutral">
                <KeepCase>{S.version.ai}</KeepCase>
              </Badge>
            )}{' '}
            {c.hearingImpaired && <Badge tone="neutral">{S.facts.hearingImpaired}</Badge>}{' '}
            {c.traditional && <Badge tone="neutral">{W.traditional}</Badge>}{' '}
            {unusable(c) && <Badge tone="amber">{W.unusable}</Badge>}
          </div>
          {unusable(c) && <div className="acq__sub">{unusable(c)}</div>}
        </div>
      ),
    },
    { id: 'language', header: S.columns.language, importance: 'low', sortable: false, cell: (c) => languageName(c, row.languageName) },
    { id: 'source', header: S.facts.source, importance: 'low', sortable: false, cell: (c) => c.source || source },
    {
      id: 'fit',
      header: S.facts.fit,
      importance: 'medium',
      sortable: false,
      cell: (c) => <Badge tone={FIT_TONE[c.match] ?? 'amber'}>{fitWord(c.match)}</Badge>,
    },
    { id: 'downloads', header: S.facts.downloads, align: 'right', importance: 'medium', sortable: false, cell: (c) => <NumberCell value={c.downloads} /> },
    {
      id: 'rating',
      header: S.facts.rating,
      align: 'right',
      importance: 'medium',
      sortable: false,
      cell: (c) => (c.votes > 0 ? c.rating.toFixed(1) : <Empty read={W.noRating} />),
    },
    {
      id: 'action',
      header: '',
      align: 'right',
      importance: 'high',
      sortable: false,
      cell: (c) => (
        <Button
          size="sm"
          variant={c.best ? 'primary' : 'default'}
          disabled={!!unusable(c) || noneLeft || (taking !== 0 && taking !== c.fileId)}
          loading={taking === c.fileId}
          onClick={() => void take(c)}
        >
          {W.useThisOne}
        </Button>
      ),
    },
  ]

  const how: Fact[] = []
  if (result) {
    how.push({ id: 'searchedBy', name: W.how.searchedBy, value: result.hash ? W.how.byFile : W.how.byTitle })
    if (!result.hash && result.original) how.push({ id: 'noFingerprint', name: W.how.noFingerprint, value: result.original })
    if (result.release) how.push({ id: 'release', name: W.how.release, value: result.release })
    if (quota?.known) {
      how.push({
        id: 'account',
        name: W.how.account,
        value: fill(W.how.accountValue, { left: formatCount(Math.max(quota.remaining, 0)), allowed: formatCount(quota.allowed) }),
      })
    }
  }
  const using =
    left == null
      ? W.using.unknown
      : noneLeft
        ? W.using.none
        : fill(W.using.some, { n: formatCount(left), what: left === 1 ? W.using.download : W.using.downloads })

  return (
    <Modal open onClose={onClose} width={980} title={<KeepCase>{name}</KeepCase>}>
      {error && (
        <Banner state="error" details={error}>
          {result ? W.addFailed : W.searchFailed}
        </Banner>
      )}
      {anew && (
        <Banner state="warning" actions={<Button onClick={search}>{W.searchAgain}</Button>}>
          {S.facts.matchedAnew}
        </Banner>
      )}
      {!result && !error && !anew && <Loading />}
      {result && (
        <>
          <Text variant="muted" as="p">
            {result.hash ? W.foundForFile : W.foundForTitle}
            {using}
          </Text>
          <details className="acq__details">
            <summary>{S.dialog.details}</summary>
            <Facts items={how} />
          </details>
          <DataTable<SubtitleCandidate>
            columns={columns}
            rows={result.candidates}
            rowKey={(c) => String(c.fileId)}
            popinBelow={SUBTITLE_PICKER_POPIN}
            stickyHeader={false}
            dense
            className="acq-list"
            empty={<Text variant="muted">{fill(W.nothingIn, { language: row.languageName })}</Text>}
          />
        </>
      )}
    </Modal>
  )
}
