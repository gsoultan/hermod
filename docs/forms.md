# Forms

A **Form** source publishes a web form and feeds each submission into its workflow.

- The page is served at `/forms/<path>`; submissions are posted to `/api/forms/<path>`.
  The path box accepts `contact`, `/contact` or `/api/forms/contact`: all name the same form.
- Build the form with **Configure Form Fields**. Fields: short text, long text (multiline),
  email, phone, website, hidden value, number, linear scale, star rating, calculated total, date,
  date and time, date range, single choice (dropdown or radio), multiple choice (checkboxes),
  consent box, repeating group, signature, image upload and file upload, plus headings, text
  blocks, dividers and page breaks.
- The builder has a field palette on the left, the form on a canvas in the middle and the chosen
  field's settings on the right, in four tabs: **Field**, **Rules**, **Style** and **Form**.
  **Preview** draws the real public page in the builder, on a desktop or a phone width, without
  saving; a preview page cannot be submitted.
- Embed it with an iframe of `/forms/<path>`, or post JSON to `/api/forms/<path>` from your own code.

## Layout, rules and steps

- **Width**: a field takes the full row or half of it (on a phone every field is full width).
- **Rules**: a field can be shown only when another answer is set, empty, equal or not equal to a
  value, includes an option, or is above or below a number. The server checks the same rules: a
  hidden field is not required, and its answer is dropped.
- **Page breaks** split the form into steps with Back and Next, and a "Step 1 of 3" line.
- **Repeating group**: rows of columns (text, number, choice, date) with an Add button, a row limit
  and per-cell checks. **Calculated** fields total other answers with a formula such as
  `sum(items.qty * items.price) + shipping`; the server works the total out again, and never
  trusts the one posted.

## Style

The **Style** tab sets the theme (light, dark, follows the visitor's system, or minimal), the
accent colour, background, card and text colours, font, text size, title weight, label position,
form width, corner rounding, spacing, a coloured header bar, alignment and a logo (PNG, JPEG, WebP
or GIF, up to 200 KB). The builder warns when text and background contrast falls below 4.5:1. The
server accepts only these known settings, so no style value can inject CSS.

## What arrives

Each answer is stored as its field's own kind of value:

| Field | Stored as |
| --- | --- |
| Text, long text, email, date, single choice | text |
| Number, scale | a number; text when the number has more digits than a JavaScript number keeps (an integer past 2^53, a long decimal), so no digit is lost |
| Phone, website, hidden value | text |
| Rating | a number |
| Consent | `true` |
| Calculated | a number, worked out on the server |
| Multiple choice | a list of the ticked options |
| Repeating group, table | a list of rows, each cell typed like its column |
| Signature | a PNG data URL (at most 300 KB) |
| Image, file | a list of `{name, type, size, sha256, data}`, `data` in base64 |

Keys the form does not ask for are dropped, except the query parameters listed in
**Include Query Params**. **Extra Params** are added, and never replace a visitor's own answer.

## Checks on the server

The browser enforces the builder's rules, and the server enforces them again, because anything
can post to the form's URL:

- required fields, email format (and, with *Strict Email Verification*, that the domain receives mail),
  choices from the options offered, number ranges and whole numbers, dates, text length
  (per field, else **Longest text answer**, default 5000 characters);
- uploads: the type is read from the file's contents, not its name; SVG, HTML, XML and scripts
  are always refused; each field sets its accepted types, size per file (default 5 MB) and number
  of files (default 1); a file name is kept without its path;
- the whole submission is capped (**Largest submission**, default 10 MB) and may carry at most 1000 keys.

An answer that breaks a rule is refused with `400` and a message naming the field.

## Where submissions are kept

Each submission, uploaded files included (base64, with name, type, size and sha256), is saved in
Hermod's platform database before the workflow reads it, and reaches the workflow at
`after.<field>`. To keep a file, write it out in a later step, for example to S3 or a database.

A submission's workflow marks it completed once it has finished with it. An hourly sweep deletes
completed submissions older than **Settings › Platform › Form Submission Retention (Days)**
(default 30; `0` keeps them forever), oldest first, at most 50,000 a sweep. A submission not yet
completed is never deleted, whatever its age.

## Spam protection

- **Page token**: the form page carries a token signed with the server's session secret, naming the
  form and when the page was served. A browser post (urlencoded or multipart) without a valid token,
  older than a day, or sent sooner than **Fastest a person can fill it in** (default 2 s) is refused
  with `403`. The token lives in the form, not a cookie, so it works in an iframe on another site.
  JSON posts from your own code skip this check but not the others.
- **Trap field**: an off-screen text box people never reach; a post that fills it is refused.
- **Rate limit**: sends per visitor per hour (default 60).
- **Captcha**: set a Cloudflare Turnstile site key and secret key to draw the widget and verify it.

Turn the token, time and trap checks off with the **Hidden trap field and time check** switch.

## Injection

- Answers are stored as data and bound as parameters; no answer is ever written into SQL.
- Everything configured (title, labels, options, help) is HTML-escaped on the page, and the page sends
  `Content-Security-Policy: default-src 'none'; script-src 'self'` (plus the captcha's own origin
  when one is used). The page's only script is Hermod's own, served from `/forms/_hermod/form.js`,
  so markup that slipped through could not run.
- A preview (`POST /api/form-preview`, editors and admins only) is kept in memory for 15 minutes and
  served at an unguessable `/forms/_preview/<id>`.
- A storage error is logged, not shown to the visitor.
- `GET /api/forms/<path>` files nothing.
