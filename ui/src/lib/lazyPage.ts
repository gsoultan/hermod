import { lazy, type ComponentType, type LazyExoticComponent } from 'react'

/** A lazily loaded page whose code can be fetched before it is rendered. */
export type PreloadablePage = LazyExoticComponent<ComponentType<any>> & {
  /** Start fetching the page's code; never throws. */
  preload: () => void
}

/**
 * React.lazy for a page, plus a preload the router calls on hover and focus.
 *
 * The router was set to preload on intent, but every page was a plain
 * React.lazy inside an inline component, which the router cannot see into:
 * hovering a link fetched nothing, and each navigation still began with
 * "download the page's code". With preload, the route's loader starts the
 * download while the pointer is still over the link.
 *
 * One import per page, shared by preload and render. A failed load is
 * forgotten, so the next attempt fetches again rather than replaying the
 * failure; the render's own failure goes to the usual chunk-recovery path.
 */
export function lazyPage<M extends Record<string, unknown>>(load: () => Promise<M>, name: keyof M & string): PreloadablePage {
  let pending: Promise<M> | null = null
  const loadOnce = (): Promise<M> => {
    pending ??= load().catch((err: unknown) => {
      pending = null
      throw err
    })
    return pending
  }
  const Page = lazy(async () => ({ default: (await loadOnce())[name] as ComponentType<any> }))
  return Object.assign(Page, {
    preload: () => {
      loadOnce().catch(() => {})
    },
  })
}
