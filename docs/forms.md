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
- Show it on your own website with **Embed on your website** (below), or post JSON to
  `/api/forms/<path>` from your own server once you allow direct posts.

## Choices from an API or a database

A dropdown, single choice or checkboxes field takes its options from one of three places, picked
under **Options come from** in the field's settings:

- **Typed in** (the default): the list you enter; each option is both what is saved and what is shown.
- **API**: a GET or POST to an http(s) address. Set the path to the list in the JSON reply
  (`data.items`; empty when the reply is the list), and in each item the **value field** (what is
  saved, e.g. `id`) and the **label field** (what people see, e.g. `name`). Paths are dot paths;
  a number picks a list entry (`rows.0.id`). Headers are written `Name: value`, one per line, and
  may use `{{secret.NAME}}`.
- **Database**: a saved SQL connection (PostgreSQL, MySQL, MariaDB, SQL Server, SQLite, Oracle) in
  the form's own vhost, and one `SELECT`. Name the **value column** (empty: the first column) and
  the **label column** (empty: the value).

**Test** loads the options on the server and shows the first of them, or why they did not load.

How it behaves:

- The server loads the options when the page is drawn, and checks each answer against the same
  options when the form is sent, so a value the source never offered is refused. The page shows
  labels; the submission carries values.
- Options are kept for **Refresh every** minutes (5 by default, up to a day). If a reload fails, the
  last options that loaded stay in use for up to 24 hours. With none, the page says the question's
  choices could not be loaded, and a submission is refused with "please try again shortly" (503)
  rather than taken unchecked.
- At most 1,000 options are kept, each value and label up to 500 characters; repeated values are
  dropped.

Safety:

- The address, headers, body, connection and query stay on the server; the page and its visitors
  see only the options. The error behind a failed load goes to the log, not to the visitor.
- An API is called with a client that refuses loopback, link-local (including the cloud metadata
  address `169.254.169.254`), unspecified and multicast addresses, checked on the address actually
  dialled, after DNS and on every redirect. Private network addresses are allowed, since an
  internal API is the ordinary case. The call has a 10 second limit and a 1 MB reply limit, and no
  proxy from the environment. An address in an error is cut to its host, so a key in it is not shown.
- A query must be a single statement that only reads; it runs in a read-only transaction that is
  always rolled back. A connection in another vhost is reported as not found. A connection that also
  serves CDC is allowed: the query runs once per refresh, not per message.
- **Test** and **Preview** resolve the vhost's secrets and connections, so they need edit rights in
  that vhost.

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

To use what an uploaded file holds, add a **Read File** step after the source and point it at the
upload field: it decodes the base64 itself and reads Excel (.xlsx), OpenDocument (.ods), CSV, TSV,
JSON, JSON lines, XML, plain text and the text of a Word file (.docx) into `rows`; an **Explode**
after it gives one record per row. An Excel, OpenDocument or Word file is detected by its contents,
so it is accepted by a field that takes `application/zip` ("ZIP, DOCX, XLSX" in the builder). See
[Structural nodes](structural-nodes.md#read-file).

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

## Embed on your website

Turn on **Let other websites show this form**, list each website under **Allowed websites**
(`https://www.example.com`, or `https://*.example.com` for every subdomain), and paste the
snippet where the form should appear:

```html
<div data-hermod-form="contact-us" data-hermod-title="Contact us"></div>
<script src="https://hermod.example.com/forms/_hermod/embed.js"
  integrity="sha384-…" crossorigin="anonymous" async></script>
```

- The form runs in an iframe on Hermod's origin. The website's own scripts cannot read or change
  what a visitor types, and the frame's `sandbox` stops it from moving the page around it.
- The page sends `Content-Security-Policy: frame-ancestors 'self' <your websites>`, so browsers
  refuse to show it anywhere else. With embedding off, or no website listed, only Hermod may frame
  it (`frame-ancestors 'self'`, `X-Frame-Options: SAMEORIGIN`). Entries are checked against a
  strict pattern (https, a host, an optional port); anything else is dropped, so an entry can
  never add to or change the page's policy. Plain `http://` is accepted only for `localhost`.
- `data-hermod-mode="button"` shows a button (`data-hermod-button` sets its text) that opens the
  form over the page; Escape or the close button closes it.
- `/forms/_hermod/embed.js` is the same file for every form. The snippet pins it with its
  `integrity` hash, so a changed copy will not run on your site; copy the snippet again after you
  update Hermod. It is served with `Access-Control-Allow-Origin: *`, which a browser needs to
  check that hash, and no credentials.
- The loader acts only on a message from Hermod's origin and from the frame it created. It resizes
  the frame and, after a send, fires a `hermod:submitted` event on the form's element. The frame's
  messages carry only its height and the thank-you address, never an answer.
- **Thank-you page opens**: *in the whole page* (default) sends the visitor's browser to
  **Or go to this page**, checked to be an `http(s)` address; *inside the frame* keeps it in the
  frame. With no address the frame shows the thank-you message.
- **iframe only**: `<iframe src="https://hermod.example.com/forms/contact-us" …>` for site builders
  that remove scripts. It keeps a fixed height, and the thank-you page opens in the frame.
- **WordPress**: paste the Script snippet into a *Custom HTML* block.

## Spam protection

- **Page token**: the form page carries a token signed with the server's session secret, naming the
  form and when the page was served. A browser post (urlencoded or multipart) without a valid token,
  older than a day, or sent sooner than **Fastest a person can fill it in** (default 2 s) is refused
  with `403`. The token lives in the form, not a cookie, so it works in an iframe on another site.
  A JSON post needs the token too, unless **Only accept sends from the form itself** is turned off
  (`allow_direct_posts`), which lets your own server post JSON straight to the form; it is still
  checked by every other rule.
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
