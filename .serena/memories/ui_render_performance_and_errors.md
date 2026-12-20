# UI rendering, preloading and error reporting (ui/)

- **React Compiler is on** (`ui/vite.config.ts`, through `@rolldown/plugin-babel`
  with `reactCompilerPreset` from `@vitejs/plugin-react`). `babel-plugin-react-compiler`,
  `@rolldown/plugin-babel` and `@babel/core` are pinned to exact versions in
  `ui/package.json`. `HERMOD_REACT_COMPILER=0` builds (and runs vitest) without it.
  Vitest uses the same config, so unit tests exercise compiled components.
  - Never read the clock in render (`new Date()`, `Date.now()`): a memoized
    render keeps the first reading. Use `useNow(active, everyMs)` from
    `src/hooks/useNow.ts`. Event handlers and query functions may read it.
  - The compiler skips (does not optimize) functions it cannot compile, such as
    `try/finally` in a component, and those run as before. That is safe; do not
    contort code to make it compile.
  - Counting a child mock's renders no longer proves the parent re-rendered: the
    compiler reuses an unchanged child element. Count with `<Profiler onRender>`
    (see `editorStoreSubscriptions.test.tsx`).
- **Lint is a gate.** `.oxlintrc.json` makes correctness and the React hook rules
  errors. `jsx-a11y/prefer-tag-over-role` is off on purpose: the tags it suggests
  carry browser default styles and change layout. Fix "setState in an effect"
  by adjusting state during render (keyed on what changed) or by `useQuery`.
- **Pages are `lazyPage(...)`** (`src/lib/lazyPage.ts`): `React.lazy` plus a
  `preload()`. Each route's `loader` calls the page's `preload()`, and Home,
  Flows, a flow and the editor also `prefetchQuery` their main data from
  `src/lib/pageQueries.ts`, so hovering a link (`defaultPreload: 'intent'`)
  loads both. A page and its loader must use the same query options from
  `pageQueries.ts` so the cache entry is shared. The router context carries
  `queryClient`.
- **UI errors reach the server**: `src/lib/errorReporter.ts` posts uncaught,
  caught (error boundary), recoverable, window and unhandled-rejection errors to
  `POST /api/ui-errors` (`internal/infra/transport/http/ui_errors.go`), which logs
  "UI error" and counts `hermod_ui_errors_total{kind}`. Bounded body and fields,
  rate limited, held until signed in, deduplicated, at most 20 per page load.
- **Tests fail on browser errors.** Vitest fails a test on any `console.error`
  except React's act() warning (`src/test/setupTests.ts`). Playwright specs import
  `test` from `ui/__tests__/fixtures.ts`, which fails a test on any uncaught page
  error. A new spec must import from there, not from `@playwright/test`.
- **Error boundaries per panel**: `PanelBoundary` (`src/components/common/`) wraps
  Home's sections, each flow tab and the editor's drawers and modals, so one
  crash shows "X could not be shown" with Try again instead of blanking the page.
  The page-level `ErrorBoundary` resets when the page changes.
- **Bundle budget** is 694,000 bytes (critical path 672.2 kB after the login
  CSS split; it was 888,000 with the full Mantine stylesheet up front).
- **Sign-in pages load a subset of Mantine's CSS.** `src/index.css` imports
  `src/styles/mantinePublic.css` (only the per-component `styles/*.layer.css`
  files the sign-in pages use, in Mantine's canonical order). The full
  `@mantine/core/styles.layer.css` loads through `loadAppStyles()`
  (`src/lib/appStyles.ts`): the root `beforeLoad` awaits it for every page but
  `/login` and `/forgot-password`, the error component waits for it in
  `WithAppStyles`, and the login page preloads it when idle. A component newly
  used on a sign-in page needs its file added to `mantinePublic.css` in
  canonical order; `appStyles.test.ts` fails until it is.
- **Home refreshes from the status socket.** `useHomeLiveRefresh`
  (`src/pages/home/liveRefresh.ts`) invalidates Home's flow, error, dead-letter
  and event lists when a dashboard frame's counts change; their timers run every
  5 minutes while the socket is live (`homePoll`) and at the old rates when not.
- **No `any` for caught errors.** Read a thrown value with `errorMessage`,
  `errorStatus`, `errorData`, `errorName`, `errorBodyText` from
  `src/lib/errorFields.ts`. `anyRatchet.test.ts` caps type-position `any` in
  production code; lower `ANY_CEILING` when you remove some.
