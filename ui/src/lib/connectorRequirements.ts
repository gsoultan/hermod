import { isRowTemplate } from './vhostSecrets';
/**
 * What each connector type minimally needs before its connection step can be
 * left.
 *
 * The wizards used to gate only the Basics step: Connection advanced with
 * every field blank and the user found out at submit, when the step that was
 * wrong was no longer on screen. This module is the single place that says
 * "for this type, these fields", in the user's words — the Next button, the
 * tooltip that explains it, and any inline messages all read from here, so
 * they cannot disagree.
 *
 * A type not listed requires nothing at the connection step. That is the
 * right default: a missing entry degrades to the old behaviour (find out at
 * submit) rather than to a step nobody can leave.
 */

export interface RequiredField {
  /** Config key, as the factory reads it. */
  key: string;
  /**
   * Other keys that satisfy this requirement. A connector whose form offers
   * both discrete host fields and a pasted URL has one requirement, not two:
   * BuildConnectionString takes whichever is present.
   */
  aliases?: string[];
  /** Human name shown in "Required: …" messages. */
  label: string;
  /** Real-looking example shown as the field placeholder. */
  example: string;
  /**
   * Whether this field is required *given the rest of the config*. Omitted
   * means always.
   *
   * A connector whose shape changes with a mode setting has requirements that
   * change with it: the metis sink needs a definition key to start a process
   * and a signal name to broadcast one, and demanding both would disable Next
   * for every configuration that is actually valid.
   */
  when?: (config: Record<string, unknown>) => boolean;
}

/**
 * The keys BuildConnectionString accepts as a whole connection string, in its
 * own precedence order (internal/factory/factory.go:1193). Any one of them
 * makes the discrete host/port fields unnecessary.
 */
const URL_KEYS = ['connection_string', 'uri', 'url'];

const hostPort = (port: string): RequiredField[] => [
  { key: 'host', aliases: URL_KEYS, label: 'Host', example: 'db.example.com' },
  { key: 'port', aliases: URL_KEYS, label: 'Port', example: port },
];

/**
 * The metis connectors reach an engine that refuses an empty project rather
 * than widening the call, and authenticate with either a token or a password.
 * `aliases` is what makes those two one requirement rather than two.
 */
const metisEngine: RequiredField[] = [
  { key: 'base_url', label: 'Engine URL', example: 'https://bpm.example.com' },
  { key: 'token', aliases: ['username'], label: 'Token or username', example: 'hermod-service' },
];

const metisConnection: RequiredField[] = [
  metisEngine[0],
  { key: 'project_id', label: 'Project ID', example: '0f8b1c2d-…' },
  metisEngine[1],
];

/**
 * The external-task source subscribes to a topic, not a project: fetch-and-lock
 * takes the topic and scopes the rest by the organization the token belongs to.
 * Reusing `metisConnection` here would demand a project the connector has no
 * field for, and disable Next on a configuration that works.
 */
const metisTaskConnection: RequiredField[] = [
  metisEngine[0],
  { key: 'topic', label: 'Topic', example: 'reverse-charge' },
  metisEngine[1],
];

const SOURCE_REQUIREMENTS: Record<string, RequiredField[]> = {
  postgres: hostPort('5432'),
  mysql: hostPort('3306'),
  mariadb: hostPort('3306'),
  mssql: hostPort('1433'),
  oracle: hostPort('1521'),
  clickhouse: hostPort('9000'),
  yugabyte: hostPort('5433'),
  db2: hostPort('50000'),
  sqlite: [{ key: 'path', label: 'Database file path', example: 'hermod.db' }],
  cassandra: [{ key: 'hosts', label: 'Hosts', example: 'node1:9042, node2:9042' }],
  scylladb: [{ key: 'hosts', label: 'Hosts', example: 'node1:9042, node2:9042' }],
  mongodb: [
    { key: 'database', label: 'Database', example: 'app' },
    { key: 'collection', label: 'Collection', example: 'orders' },
  ],
  kafka: [{ key: 'brokers', label: 'Brokers', example: 'broker1:9092, broker2:9092' }],
  metis: metisConnection,
  metis_task: metisTaskConnection,
  // The factory's case "agent" reads nothing without an agent.
  agent: [{ key: 'agent_id', label: 'Agent', example: 'Line 1 Pi' }],
  // zktecosource.NewSource refuses a source that accepts no clock.
  zkteco_adms: [{ key: 'serials', label: 'Serial numbers', example: 'CN8R2134500127' }],
  nats: [{ key: 'url', label: 'NATS URL', example: 'nats://nats.example.com:4222' }],
  rabbitmq: [
    { key: 'host', aliases: URL_KEYS, label: 'Host', example: 'rabbit.example.com' },
    { key: 'stream_name', label: 'Stream name', example: 'orders' },
  ],
  rabbitmq_queue: [
    { key: 'host', aliases: URL_KEYS, label: 'Host', example: 'rabbit.example.com' },
    { key: 'queue_name', label: 'Queue name', example: 'orders' },
  ],
  redis: [{ key: 'addr', label: 'Redis Addr', example: 'redis.example.com:6379' }],
  mqtt: [
    { key: 'broker_url', aliases: ['url'], label: 'Broker URL', example: 'tcp://mqtt.example.com:1883' },
    { key: 'topics', aliases: ['topic'], label: 'Topics', example: 'sensors/+/temp, devices/+/status' },
  ],
  websocket: [{ key: 'url', label: 'WebSocket URL', example: 'wss://feed.example.com/stream' }],
  http: [{ key: 'url', label: 'URL', example: 'https://api.example.com/changes' }],
  graphql: [{ key: 'url', label: 'Endpoint URL', example: 'https://api.example.com/graphql' }],
  webhook: [{ key: 'path', label: 'Webhook path', example: '/api/webhooks/my-source' }],
  form: [{ key: 'path', label: 'Form path', example: '/api/forms/my-form' }],
  grpc: [{ key: 'path', label: 'gRPC path', example: '/grpc/my-source' }],
  cron: [{ key: 'schedule', label: 'Cron schedule', example: '*/5 * * * *' }],
  excel: [{ key: 'pattern', label: 'Filename Pattern', example: 'reports/*.xlsx' }],
  batch_sql: [
    { key: 'cron', label: 'Cron Schedule', example: '0 * * * *' },
    { key: 'queries', label: 'SQL query', example: "SELECT * FROM t WHERE id > '{{.last_value}}'" },
  ],
};

/**
 * The RabbitMQ sink publishes to a queue, or to an exchange whose type decides
 * what else it needs (pkg/comm/sink/rabbitmq/queue_settings.go). The form sets
 * exchange_type as soon as the user picks an exchange, so an exchange still
 * waiting for its name asks for that, not for a queue.
 */
const usesExchange = (c: Record<string, unknown>) =>
  Boolean(String(c.exchange ?? '').trim() || String(c.exchange_type ?? '').trim());
const exchangeType = (c: Record<string, unknown>) =>
  String(c.exchange_type ?? '')
    .trim()
    .toLowerCase() || 'direct';
const routesByKey = (c: Record<string, unknown>) => usesExchange(c) && ['direct', 'topic'].includes(exchangeType(c));
const rabbitmqSinkRequirements: RequiredField[] = [
  { key: 'host', aliases: URL_KEYS, label: 'Host', example: 'rabbit.example.com' },
  { key: 'queue_name', label: 'Queue name', example: 'hermod-queue', when: (c) => !usesExchange(c) },
  { key: 'exchange', label: 'Exchange name', example: 'hermod-events', when: usesExchange },
  { key: 'routing_key', label: 'Routing key', example: 'orders.created', when: routesByKey },
  {
    key: 'headers',
    label: 'Headers',
    example: 'region=eu',
    when: (c) => usesExchange(c) && exchangeType(c) === 'headers',
  },
  // A routing key that changes per record cannot also say which records the
  // bound queue receives; the sink refuses to start without a binding key.
  {
    key: 'binding_key',
    label: 'Binding key',
    example: 'orders.#',
    when: (c) =>
      routesByKey(c) && String(c.queue_name ?? '').trim() !== '' && String(c.routing_key ?? '').includes('{{'),
  },
];

/** The panmail sink's channel; blank is email (`panmail.parseChannel`). */
export function panmailChannel(config: Record<string, unknown>): 'email' | 'push' | 'whatsapp' | 'telegram' {
  const raw = String(config.channel ?? '')
    .trim()
    .toLowerCase();
  return raw === 'push' || raw === 'whatsapp' || raw === 'telegram' ? raw : 'email';
}

const SINK_REQUIREMENTS: Record<string, RequiredField[]> = {
  // db_path is the key the form wrote before it was fixed; sinks saved then
  // still open their file (BuildConnectionString reads both).
  sqlite: [
    { key: 'path', aliases: ['db_path', 'connection_string'], label: 'Database file path', example: 'hermod.db' },
  ],
  // The statements are checked by the server on save, in Guided or SQL mode.
  txsql: [{ key: 'driver', label: 'Database', example: 'postgres' }],
  postgres: hostPort('5432'),
  mysql: hostPort('3306'),
  mariadb: hostPort('3306'),
  mssql: hostPort('1433'),
  oracle: hostPort('1521'),
  // The ClickHouse sink's form writes one `addr`, which is what the factory
  // hands the driver. Gating it on host and port, keys the form never sets,
  // left Next disabled for every ClickHouse sink.
  clickhouse: [{ key: 'addr', label: 'Address', example: 'clickhouse.example.com:9000' }],
  yugabyte: hostPort('5433'),
  cassandra: [{ key: 'hosts', label: 'Hosts', example: 'node1:9042, node2:9042' }],
  mongodb: [
    { key: 'database', label: 'Database', example: 'app' },
    { key: 'collection', label: 'Target Collection', example: 'orders' },
  ],
  kafka: [
    { key: 'brokers', label: 'Brokers', example: 'broker1:9092' },
    { key: 'topic', label: 'Topic', example: 'hermod.events' },
  ],
  redis: [{ key: 'addr', label: 'Address', example: 'redis.example.com:6379' }],
  // rediskv.ParseSettings refuses a sink with neither, so the factory fails
  // the workflow at start.
  redis_set: [
    { key: 'addr', label: 'Address', example: 'redis.example.com:6379' },
    { key: 'key', label: 'Key', example: 'customer:{{.after.id}}' },
  ],
  rabbitmq: [
    { key: 'host', aliases: URL_KEYS, label: 'Host', example: 'rabbit.example.com' },
    { key: 'stream_name', label: 'Stream name', example: 'hermod-stream' },
  ],
  rabbitmq_queue: rabbitmqSinkRequirements,
  // Gated on `addresses`, which is what ElasticsearchSinkConfig writes and what
  // the factory splits on. It used to demand `url`, a key neither side has, so
  // Next could never enable for an elasticsearch sink.
  elasticsearch: [{ key: 'addresses', label: 'Addresses', example: 'https://es.example.com:9200' }],
  // agentsink.New refuses a sink without its agent, device or command.
  agent: [
    { key: 'agent_id', label: 'Agent', example: 'Line 1 Pi' },
    { key: 'device_id', label: 'Device', example: 'tcp:scale' },
    { key: 'command', label: 'Command', example: 'tare' },
  ],
  http: [{ key: 'url', label: 'Destination URL', example: 'https://api.example.com/ingest' }],
  websocket: [{ key: 'url', label: 'WebSocket URL', example: 'wss://receiver.example.com/in' }],
  // The three below are gated because their factory case returns an error
  // rather than degrading: sinkmqtt.New refuses a missing broker_url or topic,
  // and the event store calls sql.Open, which cannot work without both. Saving
  // one of these without them produces a sink that only fails when it runs.
  mqtt: [
    { key: 'broker_url', aliases: ['url'], label: 'Broker URL', example: 'tcp://broker.example.com:1883' },
    { key: 'topic', label: 'Topic', example: 'hermod/events' },
  ],
  file: [{ key: 'filename', label: 'Filename', example: '/var/lib/hermod/events.jsonl' }],
  eventstore: [
    { key: 'driver', label: 'Driver', example: 'pgx' },
    { key: 'dsn', label: 'DSN', example: 'postgres://user:pass@host:5432/events' },
  ],
  s3: [
    { key: 'bucket', label: 'Bucket', example: 'my-data-lake' },
    { key: 'region', label: 'Region', example: 'us-east-1' },
  ],
  's3-parquet': [
    { key: 'bucket', label: 'Bucket', example: 'my-data-lake' },
    { key: 'region', label: 'Region', example: 'us-east-1' },
    // Without a schema the parquet writer cannot be constructed at all, so the
    // first batch fails rather than the save.
    {
      key: 'schema',
      label: 'Parquet schema',
      example:
        '{"Tag":"name=parquet_go_root, repetitiontype=REQUIRED","Fields":[{"Tag":"name=id, type=BYTE_ARRAY, convertedtype=UTF8, repetitiontype=REQUIRED"}]}',
    },
  ],
  smtp: [
    { key: 'host', label: 'Host', example: 'smtp.example.com' },
    { key: 'to', label: 'To', example: 'ops@example.com' },
  ],
  // Every one of these is refused by panmail.New rather than defaulted: the
  // gateway will not guess a provider, and a key or a from address it did not
  // authorise is a send that fails on the first message rather than at save.
  panmail: [
    { key: 'base_url', label: 'Gateway URL', example: 'https://mail.example.com' },
    { key: 'api_key', label: 'API key', example: 'pk_live_…' },
    { key: 'provider_id', label: 'Provider ID', example: '0f8b1c2d-…' },
    // The channel decides what a message is. Blank is email, which is what
    // every sink saved before channels existed sends.
    { key: 'from', label: 'From', example: 'noreply@example.com', when: (c) => panmailChannel(c) === 'email' },
    { key: 'to', label: 'To', example: '{{.email}}', when: (c) => panmailChannel(c) === 'email' },
    // FCM takes exactly one target; any of the three satisfies this.
    {
      key: 'push_tokens',
      label: 'Device tokens, topic or condition',
      example: '{{.fcm_token}}',
      aliases: ['push_topic', 'push_condition'],
      when: (c) => panmailChannel(c) === 'push',
    },
    {
      key: 'whatsapp_template_id',
      label: 'Template ID',
      example: 'order_receipt',
      when: (c) => panmailChannel(c) === 'whatsapp',
    },
    {
      key: 'whatsapp_to',
      label: 'Numbers',
      example: '{{.phone}}',
      when: (c) => panmailChannel(c) === 'whatsapp',
    },
    {
      key: 'telegram_chat_ids',
      label: 'Chats',
      example: '{{.telegram_chat_id}}',
      when: (c) => panmailChannel(c) === 'telegram',
    },
    // panmail.New refuses to start without this once either of the two is
    // templated, because between them they decide where a tenant-wide api key
    // is sent and a row would be deciding it. Asking here means the wizard says
    // so, rather than the sink failing the first time it runs.
    {
      key: 'allowed_hosts',
      label: 'Allowed gateway hosts',
      example: '*.mail.example.com',
      when: (config) => isRowTemplate(config.base_url) || isRowTemplate(config.api_key),
    },
  ],
  // The name field follows the action: the factory's metis case returns an
  // error rather than defaulting, so without these you could save a sink that
  // failed only once it ran.
  metis: [
    ...metisConnection,
    {
      key: 'definition_key',
      label: 'Definition key',
      example: 'order-fulfilment',
      when: (c) => (c.action ?? 'start_process') === 'start_process',
    },
    {
      key: 'message_name',
      label: 'Message name',
      example: 'payment-received',
      when: (c) => c.action === 'send_message',
    },
    {
      key: 'signal_name',
      label: 'Signal name',
      example: 'price-list-changed',
      when: (c) => c.action === 'broadcast_signal',
    },
  ],
  ml_dataset: [{ key: 'dataset', label: 'Dataset', example: 'customers' }],
  snowflake: [
    { key: 'connection_string', label: 'Connection String', example: 'user:pass@account/db/schema?warehouse=wh' },
  ],
  // fcm.New refuses a sink with no credentials rather than falling through to
  // the machine's ambient Google credentials, which is how a developer laptop
  // would have pushed to whatever project gcloud happened to default to. The
  // ambient path is still reachable, but it has to name its project.
  fcm: [
    {
      key: 'credentials_json',
      label: 'Service account key',
      example: '{"type":"service_account","project_id":"…"}',
      when: (c) => c.use_default_credentials !== 'true',
    },
    {
      key: 'project_id',
      label: 'Project ID',
      example: 'my-firebase-project',
      when: (c) => c.use_default_credentials === 'true',
    },
    // The subscribe actions move named devices onto a named topic, and
    // fcm.New refuses either one missing. Sending needs neither: a message may
    // carry its own destination in fcm_token/fcm_topic/fcm_condition metadata.
    {
      key: 'device_token',
      label: 'Device tokens',
      example: '{{.fcm_token}}',
      when: (c) => c.action === 'subscribe' || c.action === 'unsubscribe',
    },
    {
      key: 'topic',
      label: 'Topic',
      example: 'orders-{{.region}}',
      when: (c) => c.action === 'subscribe' || c.action === 'unsubscribe',
    },
  ],
};

/**
 * The connection-step fields still missing for a connector, in the user's
 * words. Empty means the step may be left.
 *
 * A pasted connection string satisfies the host-shaped fields it replaces and
 * nothing else. It used to satisfy every requirement the connector had: one
 * `uri` opened the gate for a MongoDB source with no database or collection,
 * which the factory reads from their own keys and cannot derive.
 */
export function missingConnectionFields(
  kind: 'source' | 'sink',
  type: string,
  config: Record<string, unknown> | undefined,
): string[] {
  const reqs = (kind === 'source' ? SOURCE_REQUIREMENTS : SINK_REQUIREMENTS)[type] ?? [];
  const cfg = config ?? {};
  const blank = (key: string) => {
    const v = cfg[key];
    return v === undefined || v === null || String(v).trim() === '';
  };
  return reqs
    .filter((f) => f.when?.(cfg) ?? true)
    .filter((f) => blank(f.key) && (f.aliases ?? []).every(blank))
    .map((f) => f.label);
}

/**
 * The connector types this module has an opinion about.
 *
 * Exported so a test can prove every entry is reachable: an entry keyed by a
 * type string no connector ever has is a gate that silently never runs, which
 * is how the s3-parquet sink kept a requirements list keyed `s3parquet`.
 */
export function typesWithRequirements(kind: 'source' | 'sink'): string[] {
  return Object.keys(kind === 'source' ? SOURCE_REQUIREMENTS : SINK_REQUIREMENTS);
}

/** The example placeholder for a required field, for use by the form. */
export function exampleFor(kind: 'source' | 'sink', type: string, key: string): string | undefined {
  const reqs = (kind === 'source' ? SOURCE_REQUIREMENTS : SINK_REQUIREMENTS)[type] ?? [];
  return reqs.find((f) => f.key === key)?.example;
}

/**
 * Every connection-step requirement for a connector, whatever the rest of the
 * config says. Exported for the end-to-end suite, which fills each one with
 * its example through the real form.
 */
export function requirementsFor(kind: 'source' | 'sink', type: string): readonly RequiredField[] {
  return (kind === 'source' ? SOURCE_REQUIREMENTS : SINK_REQUIREMENTS)[type] ?? [];
}
