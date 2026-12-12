# Forms

A **Form** source publishes a web form and feeds each submission into its workflow.

- The page is served at `/forms/<path>`; submissions are posted to `/api/forms/<path>`.
  The path box accepts `contact`, `/contact` or `/api/forms/contact`: all name the same form.
- Build the form with **Configure Form Fields**. Fields: short text, long text (multiline),
  number, email, date, date and time, date range, single choice, multiple choice, linear scale,
  table, image upload and file upload, plus headings, text blocks, dividers and page breaks.
- Embed it with an iframe of `/forms/<path>`, or post JSON to `/api/forms/<path>` from your own code.

## What arrives

Each answer is stored as its field's own kind of value:

| Field | Stored as |
| --- | --- |
| Text, long text, email, date, single choice | text |
| Number, scale | a number; text when the number has more digits than a JavaScript number keeps (an integer past 2^53, a long decimal), so no digit is lost |
| Multiple choice | a list of the ticked options |
| Table | a list of rows |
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
  `Content-Security-Policy: default-src 'none'` (plus the captcha's own origin when one is used), so
  markup that slipped through could not run.
- A storage error is logged, not shown to the visitor.
- `GET /api/forms/<path>` files nothing.
