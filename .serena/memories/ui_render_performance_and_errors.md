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
- **Bundle budget** is 888,000 bytes after the compiler (862.1 kB → 863.6 kB).
