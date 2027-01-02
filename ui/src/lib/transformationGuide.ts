/**
 * One plain sentence per transformation type: what the node does, and what to
 * do first.
 *
 * The form's header used to show only the raw type key in a badge —
 * FILTER_DATA, SCD, CHAR_MAP — and the explanation lived behind a help icon.
 * A user who does not already know the vocabulary had to open a modal to
 * learn what the node they just added even does. This map puts the answer
 * where the eyes already are, in words that assume nothing.
 */

export interface TransformationGuide {
  /** Human name for the badge, instead of the raw key. */
  title: string;
  /** What the node does — one sentence, no jargon. */
  what: string;
  /** The first thing to do — imperative, one step. */
  firstStep: string;
}

const GUIDES: Record<string, TransformationGuide> = {
  mapping: {
    title: 'Rename field',
    what: 'Renames one field on every record.',
    firstStep: 'Click a field on the left to pick it, then type its new name.',
  },
  set: {
    title: 'Set fields',
    what: 'Adds fields to every record, or overwrites existing ones.',
    firstStep: 'Click a field on the left to copy it in, or add a field and type a value.',
  },
  advanced: {
    title: 'Formulas',
    what: 'Builds new fields with formulas — combine, reformat, or compute values.',
    firstStep: 'Add a field, then pick a function from the library on the left.',
  },
  filter: {
    title: 'Filter',
    what: 'Keeps only the records that match your conditions; the rest are dropped.',
    firstStep: 'Add a condition — records must match it to continue.',
  },
  filter_data: {
    title: 'Filter',
    what: 'Keeps only the records that match your conditions; the rest are dropped.',
    firstStep: 'Add a condition — records must match it to continue.',
  },
  condition: {
    title: 'Branch',
    what: 'Sends each record down the true or the false path, based on your conditions.',
    firstStep: 'Add a condition; connect both outputs in the editor.',
  },
  switch: {
    title: 'Switch',
    what: 'Routes each record to one of several paths, based on a field value.',
    firstStep: 'Pick the field to switch on, then add one case per path.',
  },
  router: {
    title: 'Router',
    what: 'Routes each record to whichever paths match its rules.',
    firstStep: 'Add a route and its condition.',
  },
  mask: {
    title: 'Mask data',
    what: 'Hides sensitive values — emails, names, card numbers — before they travel on.',
    firstStep: 'Pick the field to mask and how to mask it.',
  },
  pii_masking: {
    title: 'Mask PII',
    what: 'Hides personal data in every field it recognises.',
    firstStep: 'Nothing required — it works as added. Preview to see the effect.',
  },
  mask_emails: {
    title: 'Mask emails',
    what: 'Hides email addresses.',
    firstStep: 'Nothing required — it works as added. Preview to see the effect.',
  },
  validator: {
    title: 'Validate',
    what: 'Checks each record against rules; failures can be dropped or routed.',
    firstStep: 'Add a rule for a field.',
  },
  validate: {
    title: 'Validate',
    what: 'Checks each record against rules; failures can be dropped or routed.',
    firstStep: 'Add a rule for a field.',
  },
  aggregate: {
    title: 'Aggregate',
    what: 'Counts, sums or averages records over a time window.',
    firstStep: 'Pick the operation and the field to aggregate.',
  },
  stateful: {
    title: 'Aggregate',
    what: 'Counts, sums or averages records over a time window.',
    firstStep: 'Pick the operation and the field to aggregate.',
  },
  // Both keys below are the *transformation*, which keeps one record. The
  // node that actually emits one record per item is in NODE_TYPE_GUIDES.
  // `fanout` is a live alias -- the Go transformer registers it, TRANSFORM_CONFIGS
  // keys on it, and an imported bundle can carry it -- and it used to claim a
  // fan-out this transformer does not do.
  foreach: {
    title: 'Expand list',
    what: 'Expands a list onto the same record, which stays a single record; downstream nodes still run once.',
    firstStep: 'Point Array Path at the list field; the expanded list lands under Result Field.',
  },
  fanout: {
    title: 'Expand list',
    what: 'Expands a list onto the same record, which stays a single record; downstream nodes still run once.',
    firstStep: 'Point Array Path at the list field; the expanded list lands under Result Field.',
  },
  lua: {
    title: 'Lua script',
    what: 'Runs your Lua code on every record.',
    firstStep: 'Edit the transform(msg) function; the example shows the shape.',
  },
  wasm: {
    title: 'WebAssembly',
    what: 'Runs a compiled WebAssembly module on every record.',
    firstStep: 'Provide the module and the function name to call.',
  },
  db_lookup: {
    title: 'Database lookup',
    what: 'Enriches each record with data looked up from a database.',
    firstStep: 'Pick the source to look up in, then map the key field.',
  },
  lookup: {
    title: 'Lookup',
    what: 'Enriches each record with a value looked up from reference data.',
    firstStep: 'Pick where to look and which field is the key.',
  },
  api_lookup: {
    title: 'API lookup',
    what: 'Enriches each record with data fetched from an HTTP API.',
    firstStep: 'Enter the URL. Put record values in as {{.after.column}}, or pick one with the { } button.',
  },
  redis_lookup: {
    title: 'Redis lookup',
    what: 'Enriches each record with a value read from Redis: a string, one hash field, or a whole hash.',
    firstStep: 'Set the address on the Connection tab, then write the key with record values as {{.after.column}}.',
  },
  redis_set: {
    title: 'Redis set',
    what: 'Writes a Redis key for each record (SET, or HSET for a hash), then passes the record on unchanged.',
    firstStep: 'Set the address on the Connection tab, then write the key with record values as {{.after.column}}.',
  },
  panmail_providers: {
    title: 'Panmail providers',
    what: 'Adds the list of email providers configured in a panmail gateway, with each one\'s id, name, type and allowed domains.',
    firstStep: 'Enter the gateway URL and an API key with the providers:read scope.',
  },
  execute_sql: {
    title: 'Run SQL',
    what: 'Runs a SQL statement for each record.',
    firstStep: 'Pick the database and write the statement.',
  },
  char_map: {
    title: 'Character cleanup',
    what: 'Replaces or strips characters in a text field.',
    firstStep: 'Pick the field and the replacement rules.',
  },
  data_conversion: {
    title: 'Convert types',
    what: 'Changes field types — text to number, a timestamp to a date in the format you pick, text to a list and back, an object to JSON for a jsonb column.',
    firstStep: 'Add a row per field, each with the type it should become.',
  },
  sampling: {
    title: 'Sample',
    what: 'Lets only a percentage of records through.',
    firstStep: 'Set the percentage to keep.',
  },
  pivot: {
    title: 'Pivot',
    what: 'Turns rows into columns.',
    firstStep: 'Pick the key field and the value field.',
  },
  unpivot: {
    title: 'Unpivot',
    what: 'Turns columns into rows.',
    firstStep: 'Pick the columns to unpivot.',
  },
  scd: {
    title: 'History tracking (SCD)',
    what: 'Tracks how records change over time, keeping old versions.',
    firstStep: 'Pick the key field that identifies a record.',
  },
  // The *transformation*, Join / Enrich. The `join` node type is the Stateful
  // Join, which has its own entry in NODE_TYPE_GUIDES.
  join: {
    title: 'Join / enrich',
    what: 'Saves each record under a key, or copies the fields of a saved record onto records with the same key.',
    firstStep: 'Pick Store or Lookup as the Join Mode, then set the Join Key.',
  },
  collect: {
    title: 'Collect',
    what: 'Gathers records into batches before passing them on.',
    firstStep: 'Set the batch size or time window.',
  },
  call_subflow: {
    title: 'Run sub-flow',
    what: 'Runs a reusable sub-flow on each record and brings its result back into the record.',
    firstStep: 'Choose the sub-flow, pin a version, then map your fields onto its inputs.',
  },
  subflow_input: {
    title: 'Sub-flow input',
    what: 'Makes this workflow a sub-flow: it starts here with the fields a caller passes in.',
    firstStep: 'List the inputs the sub-flow needs.',
  },
  subflow_return: {
    title: 'Return',
    what: 'Ends the sub-flow and hands the record back to the step that called it.',
    firstStep: 'Name it when the sub-flow has more than one Return.',
  },
  wait: {
    title: 'Wait',
    what: 'Holds each record for a fixed time before passing it on.',
    firstStep: 'Set how long to wait.',
  },
  circuit_breaker: {
    title: 'Circuit breaker',
    what: 'Stops sending records downstream after repeated failures, then retries later.',
    firstStep: 'Set the failure threshold.',
  },
  approval: {
    title: 'Approval',
    what: 'Pauses records until a person approves them.',
    firstStep: 'Choose who can approve.',
  },
  log: {
    title: 'Log',
    what: 'Writes each record to the workflow log, unchanged.',
    firstStep: 'Nothing required — add it where you want visibility.',
  },
  multicast: {
    title: 'Multicast',
    what: 'Sends a copy of each record down every connected path.',
    firstStep: 'Connect the outputs in the editor.',
  },
  fuzzy_lookup: {
    title: 'Fuzzy lookup',
    what: 'Enriches records by matching text approximately, not exactly.',
    firstStep: 'Pick the field to match and the reference data.',
  },
  term_extraction: {
    title: 'Extract terms',
    what: 'Pulls key words and phrases out of a text field.',
    firstStep: 'Pick the text field to analyse.',
  },
  ai_enrichment: {
    title: 'AI enrich',
    what: 'Asks an AI model to add information to each record.',
    firstStep: 'Describe what to add, in plain words.',
  },
  ai_mapper: {
    title: 'AI mapper',
    what: 'Asks an AI model to map your fields onto the target schema.',
    firstStep: 'Review the suggested mapping before saving.',
  },
  ai_prompt: {
    title: 'AI prompt',
    what: 'Asks an AI model a question about each record and writes the answer onto it.',
    firstStep: 'Choose the provider and model, then write the prompt.',
  },
  ai_extract: {
    title: 'AI extract',
    what: 'Asks an AI model to pull structured fields out of each record, checked against a JSON Schema.',
    firstStep: 'Choose the provider and model, then describe the fields in the schema.',
  },
  ai_summarize: {
    title: 'Summarize',
    what: 'Asks an AI model for a short summary of each record and writes it to a field.',
    firstStep: 'Choose the provider and model, then the style and length.',
  },
  ai_translate: {
    title: 'Translate',
    what: 'Translates text fields of each record with an AI model, beside the originals or in their place.',
    firstStep: 'Choose the provider and model, then the fields and the language.',
  },
  ai_embed: {
    title: 'AI embed',
    what: 'Turns a field of each record into a vector for semantic search.',
    firstStep: 'Choose a provider that embeds, then the field to embed.',
  },
  ai_agent: {
    title: 'AI agent',
    what: 'Lets an AI model work towards a goal for each record by calling only the tools you allow; tools that write wait for a person to approve them.',
    firstStep: 'Choose the provider and model, write the goal, then add the tools it may use.',
  },
  browser_robot: {
    title: 'Browser robot',
    what: 'Opens a website in its own browser for each record and works on it like a person would: signs in, fills in forms, reads pages. What it submits waits for a person to approve it.',
    firstStep: 'List the websites it may open, then add the steps or import a Chrome recording.',
  },
  ai_retrieve: {
    title: 'AI retrieve',
    what: 'Finds the documents closest to a query in a vector store and adds them, with their scores, to each record.',
    firstStep: 'Choose the provider that embedded the documents, then the store and the query.',
  },
  metis_decide: {
    title: 'Metis decision',
    what: 'Runs one of your Metis decision tables on each record and adds its outputs, so a Switch after it can route on the answer.',
    firstStep: 'Enter the Metis server, its token secret and the project, then the decision table\'s key.',
  },
  short_link: {
    title: 'Short link',
    what: 'Makes a short link on your short server for an address in each record and adds it to the record, ready for a message or email after it.',
    firstStep: 'Pick the long address, then enter the short server and its key secret.',
  },
  mimir_ask: {
    title: 'Ask documents',
    what: 'Asks a mimir-server document collection a question about each record and adds the answer with the passages it cites, or the passages alone.',
    firstStep: 'Enter the mimir server, its key secret and the collection id, then write the question.',
  },
  ai_classify: {
    title: 'AI classify',
    what: 'Asks an AI model to label each record and sends it down that label’s branch, or down unsure.',
    firstStep: 'Choose the provider and model, then add a label for each branch.',
  },
  flatten: {
    title: 'Flatten',
    what: 'Turns nested objects into one level of joined keys, so customer.address.city becomes customer_address_city.',
    firstStep: 'Choose the separator; leave Field empty to flatten the whole record.',
  },
  unflatten: {
    title: 'Unflatten',
    what: 'Rebuilds nested objects from joined keys, the reverse of Flatten.',
    firstStep: 'Use the separator the record was flattened with.',
  },
  parse_field: {
    title: 'Parse field',
    what: 'Reads a text field holding JSON, CSV, XML or key=value pairs and replaces it with the structure inside.',
    firstStep: 'Pick the field and its format.',
  },
  read_file: {
    title: 'Read file',
    what: 'Reads an uploaded file (Excel, OpenDocument, CSV, TSV, JSON, XML, text or Word) from a field, such as a form upload, into rows or text. It decodes the base64 itself.',
    firstStep: 'Pick the upload field, then add Explode after it for one record per row.',
  },
  template_render: {
    title: 'Template',
    what: 'Writes text built from the record’s fields — a message, a subject line, a key — into one field.',
    firstStep: 'Write the template; {{.name}} inserts the name field.',
  },
  field_diff: {
    title: 'Field diff',
    what: 'For a change event, lists only the columns that changed, each with its old and new value.',
    firstStep: 'List the columns to ignore, such as updated_at.',
  },
  reference_lookup: {
    title: 'Reference lookup',
    what: 'Adds columns from a CSV or Excel file to each record, matched on a key; the file is re-read when it changes.',
    firstStep: 'Upload the file, then name its key column and the record field to match.',
  },
  geo: {
    title: 'Geo',
    what: 'Computes the distance between two points on the record, or whether a point lies inside a polygon.',
    firstStep: 'Choose Distance or Inside polygon, then point at the latitude and longitude fields.',
  },
  pipeline: {
    title: 'Pipeline',
    what: 'Runs several transformations in order, as one node.',
    firstStep: 'Add the first step.',
  },
};

/**
 * Guides keyed by the node's own `type`, checked before `transType`.
 *
 * Two different nodes answer to "foreach" and `transType` cannot tell them
 * apart: TransformationForm computes it as `data.transType || node.type`, so
 * the `foreach` node type and a `transformation` with transType foreach both
 * arrive here as "foreach". They are not the same thing -- one splits the
 * message, the other expands an array onto it -- and describing both with the
 * GUIDES.foreach entry put the wrong sentence over half of them.
 *
 * "join" is the same shape: the `join` node type is the Stateful Join, and a
 * `transformation` with transType join is Join / Enrich. Both showed
 * GUIDES.join, which described combining fields with a separator -- something
 * neither does, over two editors with no separator to set.
 *
 * Node type wins over transType, matching `resolveConfigComponent`'s ordering
 * and the `nodeType` prop ForeachConfig already takes for the same reason.
 */
const NODE_TYPE_GUIDES: Record<string, TransformationGuide> = {
  foreach: {
    title: 'Fan out',
    what: 'Splits the record into one record per item in the list, and everything downstream runs again for each one.',
    firstStep: 'Point Array Path at the list field; each record gets `_item` and `_index`.',
  },
  explode: {
    title: 'Explode',
    what: 'Splits the record into one record per element of a list, keeping its other fields, and drops the list.',
    firstStep: 'Point Array Path at the list, then choose whether each element goes into a field or merges into the record.',
  },
  join: {
    title: 'Stateful join',
    what: 'Holds records until the expected number with the same key have arrived, then merges them into one record.',
    firstStep: 'Set the Correlation Key Path and the Expected Source Count.',
  },
};

/**
 * The guide for a type, with a fallback that stays honest for types this map
 * does not know yet: the raw name, no invented description.
 *
 * `nodeType` is optional because several callers have only a transType in hand.
 * Omitting it reads a shared key as the transformation, which is the safe
 * default: it is the one that does not promise a fan-out.
 */
export function guideFor(transType: string, nodeType?: string): TransformationGuide {
  if (nodeType && NODE_TYPE_GUIDES[nodeType]) return NODE_TYPE_GUIDES[nodeType];
  return (
    GUIDES[transType] ?? {
      title: transType ? transType.replace(/_/g, ' ') : 'Transformation',
      what: '',
      firstStep: '',
    }
  );
}
