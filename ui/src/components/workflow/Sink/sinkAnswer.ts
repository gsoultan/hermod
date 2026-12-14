/**
 * What a sink that continues after its write passes on to the steps after it.
 * Mirrors the engine: internal/engine/registry/sink_sequential.go
 * (answerFieldByType, answerKeysByType, panmailAnswerKeys) and
 * hermod.FailureAnswer.
 */

type SinkLike = { type?: string; config?: Record<string, any> } | null | undefined;

/**
 * Where each kind of sink puts its answer when the node names no field,
 * by category. Mirrors answerFieldByType in the engine.
 */
const FIELD_BY_CATEGORY: Record<string, string[]> = {
  sent: [
    'panmail', 'telegram', 'smtp', 'fcm', 'slack', 'discord', 'twitter',
    'facebook', 'instagram', 'linkedin', 'tiktok',
  ],
  row: [
    'postgres', 'yugabyte', 'pgvector', 'mysql', 'mariadb', 'mssql', 'oracle',
    'sqlite', 'txsql', 'clickhouse', 'cassandra', 'mongodb', 'snowflake',
    'elasticsearch', 'pinecone', 'milvus',
  ],
  published: [
    'kafka', 'nats', 'pulsar', 'kinesis', 'pubsub', 'rabbitmq',
    'rabbitmq_queue', 'mqtt', 'redis', 'redis_set',
  ],
  response: ['http'],
  record: ['salesforce', 'servicenow', 'dynamics365', 'googlesheets'],
  stored: ['file', 'ftp', 's3', 's3-parquet'],
};

const FIELD_BY_TYPE: Record<string, string> = Object.fromEntries(
  Object.entries(FIELD_BY_CATEGORY).flatMap(([field, types]) => types.map((t) => [t, field])),
);

/** What each kind of sink answers with. Mirrors answerKeysByType in the engine. */
const KEYS_BY_TYPE: Record<string, string[]> = {
  telegram: ['message_id', 'chat_id', 'date'],
  slack: ['ts', 'channel'],
  discord: ['message_id', 'channel_id'],
  smtp: ['recipients', 'duplicate'],
  fcm: ['message_id', 'count'],
  twitter: ['post_id'],
  facebook: ['post_id'],
  linkedin: ['post_id'],
  instagram: ['media_id'],
  tiktok: ['publish_id'],
  mysql: ['rows_affected', 'last_insert_id'],
  mariadb: ['rows_affected', 'last_insert_id'],
  sqlite: ['rows_affected', 'last_insert_id'],
  mssql: ['rows_affected'],
  oracle: ['rows_affected'],
  snowflake: ['rows_affected'],
  pgvector: ['rows_affected'],
  mongodb: ['id', 'matched', 'modified', 'upserted', 'deleted'],
  elasticsearch: ['id', 'index', 'version', 'result'],
  pinecone: ['id', 'upserted'],
  milvus: ['inserted', 'id'],
  clickhouse: ['rows_affected'],
  cassandra: ['applied', 'statements'],
  mqtt: ['topic', 'qos', 'message_id'],
  redis: ['stream', 'id', 'duplicate'],
  redis_set: ['key', 'written'],
  kafka: ['topic', 'partition', 'offset'],
  nats: ['stream', 'sequence', 'duplicate'],
  pulsar: ['message_id'],
  pubsub: ['message_id'],
  kinesis: ['shard_id', 'sequence_number'],
  rabbitmq_queue: ['confirmed', 'routing_key'],
  http: ['status_code', 'body'],
  salesforce: ['id', 'created', 'status_code'],
  servicenow: ['sys_id', 'number'],
  dynamics365: ['id', 'status_code'],
  googlesheets: ['updated_range', 'updated_rows'],
  file: ['path', 'size'],
  ftp: ['path', 'size'],
  s3: ['bucket', 'key', 'etag', 'size', 'version_id'],
  's3-parquet': ['bucket', 'key', 'etag'],
};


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
  ts: 'string', channel: 'string', channel_id: 'string', recipients: 'array',
  duplicate: 'boolean', count: 'number', post_id: 'string', media_id: 'string',
  publish_id: 'string', rows_affected: 'number', last_insert_id: 'number',
  id: 'any', matched: 'number', modified: 'number', upserted: 'number',
  deleted: 'number', index: 'string', version: 'number', result: 'string',
  topic: 'string', partition: 'number', offset: 'number', stream: 'string',
  sequence: 'number', shard_id: 'string', sequence_number: 'string',
  confirmed: 'boolean', routing_key: 'string', status_code: 'number', body: 'any',
  created: 'boolean', sys_id: 'string', number: 'string', updated_range: 'string',
  updated_rows: 'number', path: 'string', size: 'number', bucket: 'string',
  key: 'string', etag: 'string', version_id: 'string',
  inserted: 'number', applied: 'boolean', statements: 'number', qos: 'number',
  written: 'number',
};

/**
 * Whether the sink's write can continue to further steps. Every sink can: the
 * engine passes on written_at, attempts and duration_ms for any of them, and
 * the sinks in KEYS_BY_TYPE (and panmail, PostgreSQL, YugabyteDB) add what
 * the destination answered.
 */
export function canContinue(sink: SinkLike): boolean {
  return String(sink?.type ?? '').trim() !== '';
}

/**
 * The sinks whose preview runs the real write in a transaction it rolls back,
 * so the answer is what the database reported. Every other sink's preview
 * shows labelled samples. Mirrors previewedByWrite in the engine.
 */
const PREVIEWED_BY_WRITE = new Set(['postgres', 'yugabyte', 'mysql', 'mariadb', 'mssql', 'oracle', 'sqlite']);

/** Whether this sink's preview writes and rolls back rather than showing samples. */
export function previewsByWrite(sink: SinkLike): boolean {
  return PREVIEWED_BY_WRITE.has(String(sink?.type ?? ''));
}

/** Where the answer goes when the node names no field. */
export function defaultAnswerField(sink: SinkLike): string {
  return FIELD_BY_TYPE[String(sink?.type ?? '')] ?? 'answer';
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
    case 'postgres':
    case 'yugabyte':
      return mappedColumns(sink?.config);
    default:
      return KEYS_BY_TYPE[String(sink?.type ?? '')] ?? [];
  }
}

/** Every field the Written output carries under the answer field. */
export function writtenFields(sink: SinkLike): string[] {
  return Array.from(new Set([...answerFields(sink), ...COMMON_ANSWER_FIELDS]));
}
