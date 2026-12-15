/**
 * Markup without its tags, for a test that reads what a view drew. A tag is taken out again and again until none is
 * left, so a tag cut in two by the removal of another (`<scr<b></b>ipt>`) does not survive one pass.
 */
export function stripTags(markup: string, instead = ''): string {
  let s = markup
  for (let before = ''; before !== s; ) {
    before = s
    s = s.replace(/<[^>]*>/g, instead)
  }
  return s
}
