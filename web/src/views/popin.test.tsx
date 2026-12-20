import { describe, expect, test } from 'vitest'
import { CLIENT_POPIN } from '../components/Bits'
import { PICKER_POPIN } from '../components/ReleasePicker'
import { SUBTITLE_PICKER_POPIN } from '../components/SubtitlePicker'
import { SEARCH_POPIN } from './Search'
import { CLIENTS_POPIN as CLIENTS } from './Clients'
import { DOWNLOADS_POPIN } from './Downloads'
import { SOURCES_POPIN as SOURCES } from './Indexers'
import { POPIN as LIBRARY } from './Library'
import { REQUESTS_POPIN as REQUESTS } from './Requests'
import { POPIN as MISSING } from './Missing'
import { POPIN as SUBTITLES } from './Subtitles'
import { EPISODES_POPIN, GRABS_POPIN, SEASONS_POPIN } from './Tracked'

// The widths (px) at and below which a table moves its low and medium columns under the row. Each is what the table
// measured to need; a change here is a change to what a list shows at a width, and moves with a picture of it.
describe('the thresholds at which a table moves columns under the row', () => {
  test('the library’s', () => expect(LIBRARY).toEqual({ low: 870 }))
  test('the missing view’s', () => expect(MISSING).toEqual({ low: 804, medium: 610 }))
  test('the subtitles view’s', () => expect(SUBTITLES).toEqual({ low: 794, medium: 498 }))
  test('the requests view’s', () => expect(REQUESTS).toEqual({ low: 881, medium: 738 }))
  test('the search sources’', () => expect(SOURCES).toEqual({ low: 683, medium: 590 }))
  test('the clients’', () => expect(CLIENTS).toEqual({ low: 572, medium: 479 }))
  test('the search view’s list of releases', () => expect(SEARCH_POPIN).toEqual({ low: 653, medium: 388 }))
  test('the release dialog’s list of releases', () => expect(PICKER_POPIN).toEqual({ low: 565, medium: 312 }))
  test('the subtitle picker’s list of versions', () => expect(SUBTITLE_PICKER_POPIN).toEqual({ low: 804, medium: 471 }))
  test('a title’s seasons, episodes and grabs', () => {
    expect(SEASONS_POPIN).toEqual({ low: 730, medium: 480 })
    expect(EPISODES_POPIN).toEqual({ low: 800, medium: 570 })
    expect(GRABS_POPIN).toEqual({ low: 1, medium: 1 })
  })
})

// The reference screen is 1280 px wide. The portal's shell gives the console the whole area under its top bar, so a table's
// box grows with the screen; at the reference screen each table has the box below (px), measured once in the production
// build of the harness's stand-in shell (web/harness/shell.html, the portal's layout rules), in a browser without a
// scrollbar, on the console as of 2026-12-20. A table is meant to show all its columns at the reference screen: its top
// threshold must be below its box with at least 4 px to spare. (The box is the screen less 274 px; a table inside a
// season's row is narrower by the row's own indent: 4 px for the episodes, 8 px for the grabs.)
const BOX_AT_1280 = {
  library: 1006,
  missing: 1006,
  subtitles: 1006,
  requests: 1006,
  searchSources: 1006,
  clients: 1006,
  clientTable: 1006,
  downloads: 1006,
  seasons: 1006,
  episodes: 1002,
  grabs: 998,
  searchReleases: 1006,
  // inside the dialog, which is 900 px wide at most (the box is what its body leaves the table)
  dialogReleases: 864,
  // inside the subtitle picker's dialog, which is 980 px wide at most
  dialogSubtitles: 944,
}
describe('every table shows all its columns at the reference screen of 1280 px', () => {
  const tops: [string, number, number][] = [
    ['library', LIBRARY.low, BOX_AT_1280.library],
    ['missing', MISSING.low, BOX_AT_1280.missing],
    ['subtitles', SUBTITLES.low, BOX_AT_1280.subtitles],
    ['requests', REQUESTS.low, BOX_AT_1280.requests],
    ['search sources', SOURCES.low, BOX_AT_1280.searchSources],
    ['clients', CLIENTS.low, BOX_AT_1280.clients],
    ['the client table on downloads', CLIENT_POPIN.low, BOX_AT_1280.clientTable],
    ['downloads', DOWNLOADS_POPIN.low, BOX_AT_1280.downloads],
    ['a title’s seasons', SEASONS_POPIN.low, BOX_AT_1280.seasons],
    ['a title’s episodes', EPISODES_POPIN.low, BOX_AT_1280.episodes],
    ['a title’s grabs', GRABS_POPIN.low, BOX_AT_1280.grabs],
    ['the search view’s releases', SEARCH_POPIN.low, BOX_AT_1280.searchReleases],
    ['the release dialog’s releases', PICKER_POPIN.low, BOX_AT_1280.dialogReleases],
    ['the subtitle picker’s versions', SUBTITLE_PICKER_POPIN.low, BOX_AT_1280.dialogSubtitles],
  ]
  test.each(tops)('%s keeps a few pixels to spare', (_name, top, box) => {
    expect(top).toBeLessThan(box - 4)
  })
})
