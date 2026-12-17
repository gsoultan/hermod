# A flow's view and editor: one layout, one live store

The workflow pages after the redesign (#335, #337, #338, #340, #341). Read this
before changing anything under `ui/src/pages/workflows/`.

## One frame for both pages (#337)

The read-only view (`WorkflowDetailPage.tsx`, canvas `DetailFlowCanvas.tsx`) and
the editor (`WorkflowEditorPage.tsx`) share: their own gutter,
`components/flows/FlowHeader.tsx` (back, name with one state line, actions, ⋯),
the tabs (`flowTabs.ts`) and a canvas card.

- `components/flows/CanvasControls.tsx` is the one bottom-left bar for zoom, Fit
  and Tidy up (replaced React Flow's Controls and the header icons).
- Every step is the same card on both pages. A source/sink without a label is
  called by its connection's name, not its id. Branch outputs (Condition
  TRUE/FALSE, Approval, Switch, Router, AI Classify, Foreach, Deduplicate) are
  rows at the card's foot with the handle level with its name (`BranchOutputs`).
- Tidy up passes each step's *measured* size to dagre
  (`ui/src/workers/layoutPositions.ts`), so tall cards do not overlap. Both
  pages' Tidy up call that one function; columns are 110px apart so a line's
  rate label and add buttons fit, and a flow wider than 4000px and 3× its
  height is wrapped into rows (cut between dagre's columns, preferring a
  column with one step so no branch is split).
- Import **`@dagrejs/dagre`**, never `dagre` 0.8: under Vite 8's ESM bundle it
  looks for `window.graphlib`, which killed the layout worker ("window is not
  defined") and made Tidy up fall back to one line 280px apart. If the worker
  fails now, the hook runs the same layout on the main thread.
  `layoutPositions.test.ts` guards the import; `tidy_up_layout_e2e.spec.ts`
  checks a 56-step branching flow against a built bundle.
- Phone: actions move to a bottom bar in place of the app's tabs, tabs scroll,
  the view draws the flow top to bottom.

## Height (#335)

The redesign removed the AppShell header, so the old "viewport minus header,
fallback 60px" left a blank strip. The editor sizes from the header offset (0
without a header) and on a phone subtracts `BOTTOM_TABS_HEIGHT`
(`components/layout/nav.ts`), which the tabs, their spacer and the editor share.

## Live data in the read-only view (#341)

The view used to keep only running/stopped from the status frame. It now fills the
editor's live store from the same feed (`useWorkflowWebSockets`):
- `LiveNote` in the canvas corner: Live / Live data paused · Reconnecting… /
  Stopped.
- Card counts, errors, problems and the latest record behind the eye come from
  `WorkflowEditor/nodes/stepLive.tsx`, shared with `BaseNode` — change it once.
- Lines are `LiveEdge` (not deletable), moving only while messages cross them.
- `SampleInspector.tsx` is shared by both pages.
- The phone layout uses each card's measured height.

## A step's own state on a streaming flow

Healthy steps used to stay plain whether records passed or not; only lines
moved. `nodeLiveState` (`WorkflowEditor/live/liveHealth.ts`) now gives every
step on a live, non-scheduled flow a state, read by `useStepLive` and drawn by
`StepState` in both the editor's and the view's card header:
- **Active**: a line into or out of it moved in the last 3 s (the edge's own
  quiet window, `edgeFlows[...].band > 0`) or a run is in flight there.
- **Idle**: otherwise; "Idle 2m" once quiet a minute or more, from the newest
  `movedAt` on its lines (whole minutes, so cards do not re-render every
  second). `movedAt` is null until the page has seen a line move.
- A problem from `nodeLiveProblem` wins, with a short word (Failing, Behind,
  Stopped, Stuck, Held, Blocked, Reconnecting); its ring and note are unchanged.
- None while the flow is off, the feed is stale, a simulation is shown or
  `runView` is on (a scheduled run draws its own step state, in blue).
- The card carries `data-live`; index.css gives `active` a green edge and left
  bar. Green, not blue: blue is a scheduled run's working step and a moving line.
- `LiveInputs.edges` is optional so older callers and tests still type-check;
  the store passes its edges.

## Node settings width (#338)

The drawer width is a `clamp()` with a floor (a phone gets the whole width), and
rows break on the width they actually have: `components/common/FormRow.tsx` and
the transformation layout grid use **container queries**. Do not add
`<Group grow>` rows or media-query grids to node settings —
`formRow.test.tsx` fails on them; `node_form_space_e2e.spec.ts` measures field
widths on a phone and a laptop.

## Traces tab (#340)

Mantine `Grid h="100%"` wraps columns in an element with no height, so nothing
scrolled. The panes are now a CSS grid bounded by the tab, each scrolling on its
own; on a phone it is one pane at a time (list, then journey with "All traces").
A step is `traces/JourneyStep.tsx`; on a phone input/output sit behind a switch.

## Run view on a scheduled flow

A flow with a cron source draws its runs instead of rates: which step is
working, what each did, the lines a record crossed, and between runs a
countdown to the next one. See [live_run_progress](live_run_progress.md).

## Scroll areas that fill a flex container
- Use `FillScrollArea` (`ui/src/components/common/FillScrollArea.tsx`), never
  `<ScrollArea style={{ flex: 1 }}>` or `flex={1}`: without min-height: 0 the
  scroll area grows to its content, nothing scrolls, and an ancestor's
  overflow: hidden slices the last rows. `src/__tests__/fillScrollArea.test.ts`
  fails on the hand-written form.
- Every flex item between the bounded height and the scroll area needs
  min-height: 0 (or overflow: hidden) too: the Build tab's `Tabs.Panel` lacked
  it and the Last run panel grew past the canvas frame.
- A container with only a max-height (the phone run sheet) gives a scroll area
  no definite height under flex; lay it out as a grid with a
  `minmax(0, 1fr)` row instead.
- Measure it in a browser: `ui/__tests__/support/scroll.ts`
  (`expectScrollsToEnd`) asserts a list overflows, scrolls, and shows its last
  item uncut by any clipping ancestor; `run_panel_scroll_e2e.spec.ts` uses it.

## Saving a new workflow: where the editor goes next
`useWorkflowMutations`' save takes `{ leaving?, stay? }`. On a workflow that is
not saved yet (`/workflows/new`) the first save creates it, and then:
- toolbar Save opens the workflow list;
- the save-on-leave prompt (`leaving`) does not navigate: the operator already
  chose a destination;
- a node's settings submitted in the editor auto-save with `stay`, which reopens
  the editor at `/workflows/$id/edit` on the id from the POST reply, with
  `replace` so Back cannot reach a blank `/new` whose save would create the
  workflow again. It used to open the list after the first source was added.
  `newWorkflowStaysInEditor.test.tsx` guards it.
