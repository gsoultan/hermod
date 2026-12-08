# UI shell layout (sidebar, top header, theme)

- Theme tokens live in `ui/src/main.tsx`: neutral `gray`/`dark` scales, Tailwind's indigo as
  primary (`primaryShade` light 6, dark 5), font sizes 12/13/14/16/18, headings weight 600.
  `cssVariablesResolver` there sets body/text/default-border and two Hermod variables,
  `--hermod-line` (soft region lines) and `--hermod-sidebar`. `index.css` maps them to Tailwind
  names in `@theme inline` (`bg-sidebar`, `border-line`, …) and sets `--app-shell-border-color`.
- `Layout.tsx`: AppShell `layout="alt"`; a 52px `AppShell.Header` (breadcrumb + `ThemeToggle`)
  on every page except flow pages; no card around page content.
- Flow pages have no top header: `FlowHeader` carries the `ThemeToggle` instead.
- The open place's pages are listed under it in the sidebar from `nav.ts` `subNav()` (built from
  `approvalsTabs`/`connectionsTabs`/`activityTabs`, so they cannot drift from the hub tabs);
  `activeSubNav()` resolves the current one from `?tab=` or a nested legacy URL. The breadcrumb's
  sub-page is a menu of the same pages, for when the sidebar is folded to its rail.
- `HubPage` tabs are `hiddenFrom="sm"`: on desktop the sidebar replaces them; phones keep them.
- The theme switch is no longer in the account menu (still in Spotlight).
- Flow pages (view and editor), from sm up: `.hermod-flow-page` is a grid with one 56px header row
  (back + name | tabs | actions) and the canvas edge to edge below. `FlowHeader` and the Tabs root
  are `display: contents` there so their parts become grid cells; the Tabs root needs `!important`
  because the view sets `display: flex` inline. Phones keep the stacked layout.
- That one-row header holds only when the page (a container query, `hermod-flow`) is ≥1300px wide;
  narrower, the tabs drop to a 40px row of their own under name + actions. Tabs are never squeezed:
  a long name is what gives way (ellipsis, max 380px, full name in the `title` attribute).
- When Live logs is open (`logsOpened` in the store → `data-logs-open` on `.hermod-flow-canvas`),
  the canvas controls and minimap move up above the 250px panel. The simulation result sits top
  right, clear of Add step / Search steps.
