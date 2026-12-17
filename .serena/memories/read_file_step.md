# Read File step (pkg/comm/transformer/structure/read_file*.go)

`read_file` turns a file a record carries into rows or text. It is how a form's
upload field is used: the form source delivers `[{name,type,size,sha256,data}]`
with `data` in base64, and `base64_decode()` cannot help because it returns text.

- **Input** (`read_file_input.go`): a list of upload objects, one object, a string
  (base64 or `data:` URL when it decodes to a zip or to UTF-8, else the text
  itself) or bytes. The size limit is checked on the base64 length *before*
  decoding. `files: first` (default) reads one; `all` joins list results and
  stamps `_file` on object rows.
- **Format** (`read_file_format.go`): contents first (PDF and OLE `.xls/.doc`
  magic refused with a reason; a zip is named by its entries: `xl/workbook.xml`,
  `word/document.xml`, `mimetype` = opendocument.spreadsheet), then extension,
  then MIME type, then a text sniff. CSV is never guessed from content. A name
  that says xlsx/ods/docx on a non-zip is an error, not a fallback.
- **Zip bombs**: `openZip` sums declared sizes against
  `min(10 × maxSizeMB, 256 MB)` before inflating; archive/zip refuses an entry
  that inflates past its declared size, so the sum holds.
- **Excel is not read with tealeg here.** `read_file_xlsx.go` is its own
  streaming scanner (`scanTags`: bufio `ReadSlice('<')`/`('>')`, tags handled in
  place, one reused value buffer): workbook.xml → rels → sheet part,
  sharedStrings boxed once as `[]any`, styles.xml only to mark date formats
  (built-in ids 14–22, 27–36, 45–47, 50–58, or a custom code with d/m/y/h/s
  outside quotes and brackets). `parseDecimal` is an exact no-alloc fast path,
  fuzzed against strconv. tealeg built a few-hundred-byte object per cell
  (410 ms / 105 MB / 205 allocs a row for 10k rows vs 26 ms / 5.5 MB / ~6).
  tealeg is still what `reference_lookup`, the Excel source and ML tables use.
- **ODS** streams content.xml with `RawToken`; runs of repeated empty rows and
  cells are counted and only built when a value follows (LibreOffice repeats
  an empty row to row 1,048,576). **DOCX** streams document.xml; its text is
  capped at the file size limit.
- **Tables** all go through `tableBuilder.add(row)`: header row (1-based, 0 = none
  → lists), blank header → `column_N`, duplicate → `name_N`; `maxRows` counts raw
  rows below the header (blanks included, so a skipped run cannot hide a
  truncation); `maxFileCells` 4M; `maxCellText` 1 MiB. Readers reuse their row
  buffer; the builder copies.
- `dropContents` (default on) deletes `data` from the message's own upload maps
  and clears the cached payload.
- UI: `ReadFileConfig.tsx`; `uploadFieldPaths` finds upload-shaped fields in the
  sample; `insertExplodeAfter` re-points the node's out-edges through a new
  explode node (mode `merge`, arrayPath = target) and shifts nodes to its right
  by 280 px, or the new node covers the next one. The rows table reads
  `preview[target] ?? preview.after[target]` (a form sample previews under `after`).
- Tests: `read_file_test.go` (formats, refusals, an Excel-as-Excel-writes-it
  fixture, allocation bound, `FuzzReadFile`, `FuzzParseDecimal`, benchmarks).
