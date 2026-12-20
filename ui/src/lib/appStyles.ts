/**
 * Mantine's whole stylesheet, loaded for every page but the sign-in ones.
 *
 * The sign-in and forgotten-password pages ship only the Mantine styles they
 * use (src/styles/mantinePublic.css), so the first page a visitor sees no
 * longer waits for the other three hundred kilobytes. Every other page waits
 * for this before it renders (the root route's beforeLoad), so it never shows
 * a component without its styles, and the sign-in page fetches it while the
 * visitor types, so signing in does not wait for it either.
 */

/** Pages that render with the sign-in subset alone. */
const PUBLIC_STYLE_PATHS = new Set(['/login', '/forgot-password']);

/** Whether a page can render before the whole stylesheet has loaded. */
export function rendersWithoutAppStyles(pathname: string): boolean {
  return PUBLIC_STYLE_PATHS.has(pathname);
}

type Importer = () => Promise<unknown>;

const importStyles: Importer = () => import('@mantine/core/styles.layer.css');

/**
 * Loads the stylesheet once, however often it is asked for. A failed load is
 * forgotten, so the next navigation tries again instead of failing forever.
 */
export function createAppStylesLoader(load: Importer = importStyles): () => Promise<void> {
  let pending: Promise<void> | null = null;
  return () => {
    pending ??= load().then(
      () => undefined,
      (err: unknown) => {
        pending = null;
        throw err;
      },
    );
    return pending;
  };
}

export const loadAppStyles = createAppStylesLoader();

/** Starts loading the stylesheet when the browser is idle. */
export function preloadAppStylesWhenIdle(): () => void {
  const start = () => { void loadAppStyles().catch(() => {}); };
  if (typeof window.requestIdleCallback === 'function') {
    const id = window.requestIdleCallback(start, { timeout: 2_000 });
    return () => window.cancelIdleCallback(id);
  }
  const id = window.setTimeout(start, 500);
  return () => window.clearTimeout(id);
}
