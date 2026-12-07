# UI dependency upgrades (ui/, bun)

The UI uses bun: `bun add` in `ui/` updates `package.json` and `bun.lock`. To
check an upgrade, run the same gates CI runs: `bun run typecheck`,
`bun run lint`, `bunx vitest run`, `bun run build`, `bun run budget`, then the
Playwright spec list from `.github/workflows/ci.yml` against
`./scripts/dev.sh --sqlite --reset --detach`.

- **Bundle budget (`ui/scripts/check-bundle-budget.mjs`) is gated in CI.** The
  whole Mantine core stylesheet (`@mantine/core/styles.layer.css`, imported in
  `src/index.css`) is on the login route, so a Mantine minor bump that adds
  components grows the critical path. 9.5.2 → 9.9.0 took CSS from 254.9 kB to
  291.7 kB and raised the budget to 880,000 bytes. Before raising it again,
  bisect which package caused the growth (pin it back, rebuild, compare
  `--report`) and record the measurement in the script's comment.
- **TanStack Router 1.171 types a route's `error` as `unknown`.**
  `errorComponent` handlers pass it to `ErrorPage`, which takes `unknown` and
  turns a non-Error into an Error itself (`asError`). Do not cast it back to
  `Error` in `router.tsx`.
- **Playwright version in this repo is pinned** (`@playwright/test` in the root
  `package.json`). A machine whose installed Chromium is a different build needs
  `launchOptions.executablePath` set in a throwaway config; do not commit it.
- `zkteco_e2e.spec.ts` builds its serial from `Date.now()` and asserts the
  delivered body has no `"99"`, so it fails when the timestamp contains 99. A
  failure there with `device_sn` containing 99 is that flake, not a regression.
