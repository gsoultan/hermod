# Browser Robot step: design

Source: section 7 of the AI automation plan ("desktop/browser robots"). A workflow step that works a
website the way a person does, for systems that have no API.

## Goals

- A `browser_robot` step that runs a fixed list of steps (go to, click, fill, select, press, wait, read,
  read a table), or hands a goal to a language model that picks those steps itself.
- Steps can be recorded in Chrome (DevTools Recorder, JSON export) and imported.
- It reaches only the hosts the step lists. Logins come from vhost secrets and never appear in the record,
  the run history or what the model is shown.
- Nothing is submitted until a person approves, unless the step opts out.
- Screenshots are in the run history, not in the record that goes on to the sinks.

Out of scope: controlling installed Windows or macOS programs, file downloads and uploads, captchas, and
elements inside iframes.

## Approaches

| Approach | For | Against |
|---|---|---|
| `chromedp` | Known library | Large generated dependency; it does not put iframes, workers and pop-ups behind the host list |
| Playwright sidecar | Rich API | A Node service to ship, secure and version beside one Go binary |
| **Small DevTools client in `pkg/browser` (chosen)** | No new dependency (`gorilla/websocket` is already one); every target is paused until the host list is on it | We own about 300 lines of protocol code |

## Shape

- `pkg/browser/cdp`: DevTools protocol over one WebSocket: calls, events, sessions.
- `pkg/browser`: finds or starts a browser, one throwaway profile per run, the host list, the write hold,
  page actions, screenshots.
- `internal/engine/registry/nodes/browser`: the step: config, run, approval, the model loop.

**Where the browser comes from.** `HERMOD_BROWSER_URL` (a DevTools endpoint, such as a headless Chrome
container) or `HERMOD_BROWSER_PATH` or a Chrome found on `PATH`. Hermod's own image has no browser, so
containers use the URL. `HERMOD_BROWSER_MAX` (default 2) runs at once per process.

**Host list.** Every request of every target goes through `Fetch.requestPaused`; one to a host not listed is
refused. WebSockets do not pass through Fetch, so they are checked separately. A locally started browser also
gets a filtering proxy as its only way out.

**Approval.** A live page cannot wait hours for a person. So the run goes up to the first step marked
`submit`, takes a screenshot, and creates an approval holding the steps done and the one it wants to do. On
approval the robot starts again from the beginning, repeats exactly those steps, and submits. Rejection takes
the `rejected` output. One approval covers the submit steps of one run.

**Goal mode.** The model sees the page as text: visible controls with references, and clipped page text,
marked as untrusted. Its tools are go to, click, fill, select, press, submit and finish. Until a submit is
approved, any request that is not GET, HEAD or OPTIONS is refused by the browser itself, so a click that
would send something fails and the model is told to use submit. Sign-in steps run before the model starts,
so it never sees the password. After the approved submit the model may read the result but not submit again.

**After a submit** a failure is `ErrOutcomeUnknown`: it is not retried, because that could submit twice.

**Preview.** A preview checks the settings and opens no browser: a simulation must write nothing, and a
website cannot be rolled back. "Run once" is the way to try a robot.
