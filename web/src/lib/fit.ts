// The height the console takes.
//
// The console's layout keeps its list of views in place while the content
// scrolls, which needs a height from what holds it. The portal's page gives an
// app none: it is a column at least as high as the window that scrolls as a
// whole, and in it the layout would grow with its content and its list would
// scroll away with the page. So the console takes the height the window has
// left itself: the window's height, less what stands above the console's root,
// less what stands below it — the padding, border and margin its ancestors end
// with. The stylesheet makes that the root's smallest height (--acq-fit, in
// app.css), with a least height below which the page scrolls as before.
//
// A host that gives the console a height is taken at its word. The root is
// `height: 100%`, which only resolves against a height the host set; the probe,
// an empty child that is `height: 100%` too, is as high as that resolves, so
// above zero the window is not measured and the stylesheet fills what is given.
import { useLayoutEffect, type RefObject } from 'react'

const px = (value: string) => parseFloat(value) || 0

/**
 * Keep --acq-fit on `root` at the height the window has left for it, in whole
 * pixels, rounded down so the page never scrolls by a part of one. Measured
 * when the window changes and when anything around the root changes its size;
 * nothing it reads depends on the height it sets, so setting it settles at
 * once.
 */
export function useWindowFit(root: RefObject<HTMLElement>, probe: RefObject<HTMLElement>) {
  useLayoutEffect(() => {
    const el = root.current
    const given = probe.current
    if (!el || !given) return
    let last: string | null = null
    const fit = () => {
      let next = ''
      if (given.offsetHeight === 0) {
        // where the root starts in the page, whatever has scrolled
        let top = el.getBoundingClientRect().top
        let below = 0
        for (let a = el.parentElement; a; a = a.parentElement) {
          const style = getComputedStyle(a)
          top += a.scrollTop
          below += px(style.paddingBottom) + px(style.borderBottomWidth) + px(style.marginBottom)
        }
        next = `${Math.max(0, Math.floor(document.documentElement.clientHeight - top - below))}px`
      }
      if (next === last) return
      last = next
      if (next) el.style.setProperty('--acq-fit', next)
      else el.style.removeProperty('--acq-fit')
    }
    fit()
    window.addEventListener('resize', fit)
    // The page around the root: a bar above it that wraps, a padding that
    // changes with the window's width, a host that starts to give a height.
    // Measured in the next frame: a height set while the sizes are being
    // reported would change the very boxes that are reported.
    let frame = 0
    const around =
      typeof ResizeObserver === 'undefined'
        ? null
        : new ResizeObserver(() => {
            cancelAnimationFrame(frame)
            frame = requestAnimationFrame(fit)
          })
    around?.observe(given)
    for (let a = el.parentElement; a; a = a.parentElement) around?.observe(a)
    return () => {
      window.removeEventListener('resize', fit)
      around?.disconnect()
      cancelAnimationFrame(frame)
      el.style.removeProperty('--acq-fit')
    }
  }, [root, probe])
}
