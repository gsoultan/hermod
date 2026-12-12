# UI shell layout (sidebar, top header, theme)

- Theme tokens live in `ui/src/main.tsx`: neutral `gray`/`dark` scales, Tailwind's indigo as
  primary (`primaryShade` light 6, dark 5), font sizes 12/13/14/16/18, headings weight 600.
  `cssVariablesResolver` (`ui/src/lib/cssVariablesResolver.ts`) sets body/text/default-border and
  the Hermod variables: `--hermod-shell-line` (the shell's own edges: sidebar, header, bottom tabs;
  one step softer than `--hermod-line`, kept so by `shellLine.test.ts`),
  `--hermod-line` (soft region lines), `--hermod-line2` (control borders), `--hermod-sidebar`,
  and the design's surfaces `--hermod-surface` / `--hermod-subtle` / `--hermod-hover`. `index.css` maps them to Tailwind
  names in `@theme inline` (`bg-sidebar`, `border-line`, …) and sets `--app-shell-border-color` to `--hermod-shell-line`.
- `Layout.tsx`: AppShell `layout="alt"`; a 52px `AppShell.Header` (breadcrumb, then a Live pill
  driven by the layout's own dashboard socket, the bordered `ThemeToggle`, and a bell linking to
  Activity › Errors with a dot when errors need fixing) on every page except flow pages.
- Sidebar, top to bottom: logo + "Hermod" + `EnvironmentLine` (env dot and name, else the release
  tag), the search box (opens Spotlight), nav `Main` with five places and quiet count pills
  (`.hermod-nav-count`; red for flows with problems and errors), then nav `Settings and account`
  with Settings and the account menu. The open place has an accent bar (`::before`).
- Flow pages have no top header: `FlowHeader` carries the `ThemeToggle` instead.
- The open place's pages are listed under it in the sidebar from `nav.ts` `subNav()` (built from
  `approvalsTabs`/`connectionsTabs`/`activityTabs`, so they cannot drift from the hub tabs);
  `activeSubNav()` resolves the current one from `?tab=` or a nested legacy URL. The breadcrumb's
  sub-page is a menu of the same pages, for when the sidebar is folded to its rail.
- `HubPage` shows its tabs on every screen as the design's underlined row (`.hermod-tabs`), the
  sidebar's list of the same pages notwithstanding. Hub pages, Home and Flows are centred at
  max-width 1120; Settings at 880, grouped Workspace / Platform / You (`SettingsRow.group`).
- Lists that the design draws as tables use `components/table/TableCard` (+ `LinkRow`): Flows and
  Home (`FlowsTable`), Connections, Approvals › Held messages, Activity › Logs. Each table card is
  `position: relative` so a `VisuallyHidden` header label cannot escape the scroller and widen the
  page (layout audit caught that at 1024 and 390).
- Per-flow throughput and last event are derived client-side from `total_processed` deltas
  (`useFlowActivity`); the API has neither. Home's strip reads `/api/dashboard/history?window=1h`;
  latency there is the engine's average, there is no percentile.
- The theme switch is no longer in the account menu (still in Spotlight).
- Flow pages (view and editor), from sm up: `.hermod-flow-page` is a grid with one 56px header row
  (back + name | tabs | actions) and the canvas edge to edge below. `FlowHeader` and the Tabs root
  are `display: contents` there so their parts become grid cells; the Tabs root needs `!important`
  because the view sets `display: flex` inline. Phones keep the stacked layout.
- That one-row header holds when the page (a container query, `hermod-flow`) is ≥1280px wide;
  narrower, the tabs drop to a 40px row of their own under name + actions. Tabs are never squeezed
  or scrolled: the name gives way (min 180px, max 560px, ellipsis, full name in `title`). Run with
  input lives in the Test ▾ menu to keep the actions narrow. The editor name is an input: it needs
  `field-sizing: content` and a `left` shift (not a negative margin) or the column stops at ~20 chars.
- Anything else on a flow page (paused card, changes missing, fixes to review) goes inside
  `.hermod-flow-notices`, a full-width auto row between header and canvas. A child placed straight
  in the grid lands in the next free cell, under the canvas in column 1 (the old promotion strip did).
- When Live logs is open (`logsOpened` in the store → `data-logs-open` on `.hermod-flow-canvas`),
  the canvas controls and minimap move up above the 250px panel. The simulation result sits top
  right, clear of Add step / Search steps.
- The flow grid's last column must be plain `1fr`, and the canvas cell needs `min-width: 0`.
  `minmax(max-content, 1fr)` lets a spanning item's max-content (long trace ids, log lines) widen
  the column, which stretched Traces, Logs and Tuning to ~16,000px.
- Every page except flow pages is framed by `.hermod-page` in Layout (max-width 1120px, centred), so
  every h1 starts at the same left edge. Pages inside it do not set their own `mx="auto"`.
- Tables with two flexible columns give both `maxWidth: 0` so they share the width and truncate.
  The Flows table (Home and Flows) shows no route at all, by the owner's call: a long name wraps to
  two lines (`.hermod-name-wrap`, line-clamp). On a phone it fits the screen (`TableCard phoneFit`):
  cells marked `hermod-wide-col` hide and `hermod-fit-col` shrinks to content.
- Form cards (My account) use `.hermod-account-row` (not `.hermod-form-row`, which is FormRow's): a 180px label column and the field, one column
  on phones. Release notes Markdown is parsed by `pages/system/releaseNotes.ts`, never shown raw.
- Updates reach open tabs by themselves. Each UI build has an id (`HERMOD_BUILD_ID`, random if unset):
  the bundle carries it as `__HERMOD_BUILD__` and the build writes `/build.json` (not precached by
  the service worker). `UpdateWatcher` (main.tsx) compares the two on open, on focus or visibility,
  and every minute, and reloads into the new build, or shows a Reload notice when a form or the flow
  editor holds unsaved changes (`useUnsavedChanges` and `registerUnsavedCheck`). If the reload did not
  move the tab (session key `hermod-update-tried-for` already holds the served build), an old service
  worker is answering with its stored page: `forceIntoBuild` unregisters every worker, deletes every
  Cache Storage entry and reloads, once per build (`hermod-update-forced-for`); only then the notice.
  The notice's Reload button calls `forceIntoBuild` too: a plain `location.reload()` went back
  through the old worker, so the notice reappeared after every click. `vite:preloadError`
  reloads once a minute at most; a second failure inside that minute calls `forceIntoBuild` (Safari
  kept failing every chunk after v1.30.4 to v1.30.5 until site data was cleared; a hard reload did not
  help), a third gives up. A chunk error the router catches renders the eager `ChunkLoadFailed`
  notice (its Reload calls `forceIntoBuild`), never the lazy Layout or ErrorPage, which fail too. The server answers a missing file with a 404, never index.html
  (`servesIndexForMissingPath`), so a deleted old chunk is a failed import, not a MIME error.
- Page loads are NetworkFirst in the service worker (cache `hermod-shell`, one key `/index.html`,
  5 s timeout); there is no precached `navigateFallback`. With the fallback, the first load after
  an upgrade rendered the previous release from the precache. Offline still loads the last shell.
- The service worker has no precache (only the web manifest, which the plugin always adds): built
  files are cached as used (`hermod-assets`, CacheFirst on `/assets/`). A precache made one failed
  download keep the old worker, and the old UI, forever. `public/sw-takeover.js` (importScripts)
  reloads open tabs once when the new worker replaces one whose precache holds `index.html`
  (v1.30.4 and older), because builds before v1.30.3 have no `UpdateWatcher` and a browser stayed on
  them (old Flows table with Route, sidebar showing the server's newer version). It must not await
  the reloads in `activate`: a page load waits for activation. Served `no-cache` (cache_headers.go).

## Flow tabs (Traces, Logs, Tuning)
- Logs: `tabs/FlowLogsTable.tsx` on TableCard with `phoneFit`; levels are quiet StatePills (ERROR err, WARN warn, INFO info, DEBUG off).
- Traces: list rows `.hermod-trace-row` (selected = inset primary bar); journey steps (`traces/JourneyStep.tsx`) sit on a hairline timeline with a dot, name in sentence case, "Input"/"Output" labels. Heading is "Journey" (h2).
- Tuning: each block is a `tabs/TuningSection` (h2 + lede + card; `bare` when the content brings its own cards). Live readings reuse Home's `.hermod-stats` strip (`.hermod-stats-6`: 6/3/2 across); Sinks and Steps are TableCards; breaker and impact are quiet StatePills.
- Never pass `style` to StatePill: it replaces the pill's own style and drops the dot. Wrap it in a Box instead.
