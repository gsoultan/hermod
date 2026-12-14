/**
 * What a sink that continues after its write passes on to the steps after it.
 * Mirrors the engine: internal/engine/registry/sink_sequential.go
 * (answerFieldByType, panmailAnswerKeys) and hermod.FailureAnswer.
 */

type SinkLike = { type?: string; config?: Record<string, any> } | null | undefined;

/** The sinks whose write can continue, with an answer to pass on. */
const CONTINUABLE = new Set(['panmail', 'telegram', 'postgres', 'yugabyte']);

const MESSAGING = new Set([
  'panmail', 'telegram', 'smtp', 'fcm', 'slack', 'discord', 'twitter',
  'facebook', 'instagram', 'linkedin', 'tiktok',
]);
const DATABASE = new Set([
  'postgres', 'yugabyte', 'pgvector', 'mysql', 'mariadb', 'mssql', 'oracle',
  'sqlite', 'txsql', 'clickhouse', 'cassandra', 'mongodb', 'snowflake',
  'elasticsearch',
]);

const PANMAIL_KEYS: Record<string, string[]> = {
  email: ['message_id', 'status'],
  push: ['message_id', 'deliveries'],
  whatsapp: ['message_id', 'status', 'deliveries'],
  telegram: ['message_id', 'deliveries'],
};

/** Every answer carries these, whatever the sink. */
export const COMMON_ANSWER_FIELDS = ['written_at', 'attempts', 'duration_ms'];

/** What the Failed output carries under the same field. */
export const FAILURE_ANSWER_FIELDS = ['error', 'error_code', 'attempts'];

export const ANSWER_FIELD_TYPES: Record<string, string> = {
  message_id: 'string', status: 'string', deliveries: 'array', chat_id: 'string',
  date: 'number', written_at: 'string', attempts: 'number', duration_ms: 'number',
  error: 'string', error_code: 'string',
};

/** Whether this sink offers "Continue after this write". */
export function canContinue(sink: SinkLike): boolean {
  return CONTINUABLE.has(String(sink?.type ?? ''));
}

/** Where the answer goes when the node names no field. */
export function defaultAnswerField(sink: SinkLike): string {
  const type = String(sink?.type ?? '');
  if (MESSAGING.has(type)) return 'sent';
  if (DATABASE.has(type)) return 'row';
  return 'answer';
}

/** The field the node's answer goes under: the one it names, else the default. */
export function answerFieldName(data: Record<string, any>, sink: SinkLike): string {
  const named = String(data?.answerField ?? '').trim();
  return named || defaultAnswerField(sink);
}

/** The columns a database sink writes, from its column mappings. */
function mappedColumns(config: Record<string, any> | undefined): string[] {
  let raw = config?.column_mappings;
  if (typeof raw === 'string') {
    try {
      raw = JSON.parse(raw);
    } catch {
      return [];
    }
  }
  if (!Array.isArray(raw)) return [];
  const cols = raw
    .map((m: any) => String(m?.target_column ?? m?.targetColumn ?? '').trim())
    .filter(Boolean);
  return Array.from(new Set(cols));
}

/** The fields this sink's own answer has, before the common ones. */
export function answerFields(sink: SinkLike): string[] {
  switch (String(sink?.type ?? '')) {
    case 'panmail': {
      const channel = String(sink?.config?.channel || 'email').toLowerCase();
      return PANMAIL_KEYS[channel] ?? PANMAIL_KEYS.email;
    }
    case 'telegram':
      return ['message_id', 'chat_id', 'date'];
    case 'postgres':
    case 'yugabyte':
      return mappedColumns(sink?.config);
    default:
      return [];
  }
}

/** Every field the Written output carries under the answer field. */
export function writtenFields(sink: SinkLike): string[] {
  return Array.from(new Set([...answerFields(sink), ...COMMON_ANSWER_FIELDS]));
}
