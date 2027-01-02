# Browser robots

A **Browser Robot** step (`browser_robot`) opens a website in a browser of its own for each record and works on
it the way a person would: it signs in, fills in forms, clicks, and reads what the page shows. Use it for a
supplier portal, an old ERP screen or a government form that has no API. When there is an API, use that.

It works in one of two ways:

| Mode | What happens |
|---|---|
| **Follow fixed steps** (`steps`) | The same steps every time. No AI is used and nothing leaves your network except to the website. |
| **Let a model work towards a goal** (`goal`) | An AI model reads each page and decides the next action, until it reports the goal is reached. |

The robot works on **websites only**. It does not control programs installed on a computer.

## What a worker needs

The worker that runs the flow needs a recent Chrome or Chromium, in one of two ways:

- **On the same machine**: install Chrome, Chromium or Edge. Hermod finds it and starts one for each run.
- **In a container**: run a headless Chrome beside Hermod and set `HERMOD_BROWSER_URL`. Hermod's own image has
  no browser in it, so this is the way on Docker and Kubernetes. See
  [`deploy/compose/compose.yaml`](../deploy/compose/compose.yaml) for an example.

| Variable | Meaning |
|---|---|
| `HERMOD_BROWSER_URL` | Address of a running Chrome's DevTools port, such as `http://chrome:9222`. |
| `HERMOD_BROWSER_PATH` | The browser program to start, when Hermod does not find it by itself. |
| `HERMOD_BROWSER_MAX` | Runs open at the same time in this worker. Default 2. Others wait their turn. |
| `HERMOD_BROWSER_NO_SANDBOX` | `true` turns Chrome's own sandbox off. Chrome needs this when it runs as root; run Hermod as another user instead where you can. |

These are environment variables and not step settings on purpose: a workflow must not choose which program the
server starts.

**Keep the DevTools port private.** Whoever can reach it controls the browser. Put the Chrome container on a
network that only Hermod can use, publish no port for it, and let that network reach only the websites the
robots need.

## Set up a robot

1. Add **Browser Robot** from the AI group of the step palette.
2. List the **allowed websites**: `shop.example.com`, `*.example.com` (every name under it), or
   `localhost:8080`. Without a port, every port of that name is allowed.
3. Give the **start page**, then add the steps. Or record them: open the **Recorder** panel in Chrome's
   developer tools, do the work once, export it as JSON, and choose **Import a Chrome recording**. Passwords in
   the recording are left out.
4. Mark the step that sends something with **This step submits**.
5. Wire **Done** to the next step. **Rejected** takes the records a person refused.

### The steps

| Action | Key | Needs |
|---|---|---|
| Open a page | `goto` | `url` |
| Click | `click` | `selector` |
| Fill in a field | `fill` | `selector`, `value`. Dates are written `2026-01-31`. |
| Choose from a list | `select` | `selector`, `value` (the option's text or value) |
| Press a key | `press` | `key`, such as `Enter` |
| Wait for something | `wait` | `selector`, `text`, or both |
| Read a value | `read` | `selector`, `as` (the record field), and `attribute` to read one instead of the text |
| Read a table | `read_table` | `selector`, `as`. Gives a list with one object for each row, named by the column headings. |
| Take a screenshot | `screenshot` | |

`selector` is CSS, or XPath after `xpath/`. `text` narrows it to the element that shows that text. `url`, `text`
and `value` take `{{.field}}` and `{{secret.NAME}}`. A selector takes neither, so a record can never choose what
the robot clicks. Each step waits up to `timeout` (default 15s, at most 2m) for its element to be there, usable
and not covered.

### Passwords

Keep them in the vhost's secrets and use `{{secret.NAME}}`. A password typed into a password field's step is moved
there when the workflow is saved. A secret's value is replaced with `••••` in the run history, the approval and
errors, and is drawn as dots in pictures. A website that shows a secret back in some other form, such as half of it, cannot
be recognised.

## Approval

**Ask a person before submitting** is on by default. The robot stops before the step that submits, and the
record waits under **Approvals → Held messages**, with the values filled in and a picture of the page.

- **Approve**: the robot opens the website again in a clean browser, repeats the steps before the submit, and
  submits. Mark every step that sends something: the robot stops at the first one, so a step that
  sends and is not marked would happen twice. One approval covers all the marked steps, and the approval lists the later ones.
- **Reject**: nothing is sent and the record leaves by **Rejected**.
- **The step was changed in between**: nothing is sent and the record fails, because what the person approved is
  no longer what would happen.

With approval off the robot submits at once. The step says **Submits unreviewed** on the canvas, and checking
the workflow warns about it.

## Goal mode

The model gets the goal, the record, and an outline of each page: its text and its fields and buttons. It answers with
one action at a time. It never gets the steps' secrets: put signing in under **Sign-in steps**, which
run before the model starts.

What a page or a record says is given to the model as data. A page can still try to talk a model into something,
so the limits do not depend on the model:

- The robot reaches the allowed websites only.
- Until a person approves, every request that would send data (anything but reading) is stopped, whichever button the
  model clicks. To send, the model must ask, and the person sees the button, the values and the picture.
- After approval the button must still have the same name. Then it submits once, and after that the model can only
  read.

Limits: `maxSteps` (turns; default 15, at most 40), `maxTotalTokens` (default 150,000, at most 1,000,000) and
`timeout` (default 5m, at most 15m). The model connection, saved or its
own, the data residency rule, data masking and AI budgets are those of the other
[AI steps](ai-automation.md). The answer goes to `browser_robot_answer`.

## Run history

Each run keeps what the robot did in `browser_robot_run`, and pictures beside the step on the **Runs** tab.
Choose every step, only the last page, or none. Pictures show what the page shows, customer details
included, are kept as long as the traces are, and are not part of the record sent to the next step. At most 20
pictures (2 MB) are kept for one step.

A test or preview of the flow opens no browser.

## When something fails

- **Before the submit**, the record fails as at any other step and can be retried.
- **During or after the submit**, Hermod cannot know whether the website took it. The record is not sent again
  by itself: it fails with an error that says so. Check the website before you replay it.
- Hermod delivers at least once. If a worker stops in the middle of a submit, the record can be redelivered, so
  prefer websites where a repeated order number is refused, or read for it first.

## Limits

- Frames (`<iframe>`), file uploads and downloads are not supported.
- It does not solve captchas or get past bot protection, and should not be used against a website whose terms forbid
  automation.
- A website that changes something on a plain page view (GET) cannot be held for approval by the request guard. Mark the
  step instead.
- A browser Hermod starts connects directly. It does not go through a company proxy; run the Chrome container
  with its own proxy settings for that.
- With `HERMOD_BROWSER_URL`, the allowed websites are enforced inside that browser, where requests the browser
  makes for itself are not seen. That is why the container's network should be restricted too.
