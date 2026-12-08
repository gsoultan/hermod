/**
 * What each connection type looks like in a list: a two-letter mark, its
 * colour and the name people know it by. One table for every list that shows
 * a source or sink, so a Postgres source reads the same on Home, Flows and
 * Connections.
 */

interface TypeLook { code: string; color: string; label: string }

const LOOKS: Record<string, TypeLook> = {
  postgres: { code: 'PG', color: '#336791', label: 'PostgreSQL' },
  postgresql: { code: 'PG', color: '#336791', label: 'PostgreSQL' },
  pgvector: { code: 'PG', color: '#336791', label: 'Pgvector' },
  yugabyte: { code: 'YB', color: '#FF6E42', label: 'YugabyteDB' },
  mysql: { code: 'MY', color: '#00758F', label: 'MySQL' },
  mariadb: { code: 'MA', color: '#003545', label: 'MariaDB' },
  mssql: { code: 'MS', color: '#A91D22', label: 'SQL Server' },
  sqlserver: { code: 'MS', color: '#A91D22', label: 'SQL Server' },
  oracle: { code: 'OR', color: '#C74634', label: 'Oracle' },
  mongodb: { code: 'MG', color: '#13AA52', label: 'MongoDB' },
  sqlite: { code: 'SL', color: '#0F80CC', label: 'SQLite' },
  clickhouse: { code: 'CH', color: '#F5B400', label: 'ClickHouse' },
  snowflake: { code: 'SF', color: '#29B5E8', label: 'Snowflake' },
  timescale: { code: 'TS', color: '#FDB515', label: 'TimescaleDB' },
  elasticsearch: { code: 'ES', color: '#00A9A5', label: 'Elasticsearch' },
  kafka: { code: 'KF', color: '#231F20', label: 'Kafka' },
  rabbitmq: { code: 'RB', color: '#FF6600', label: 'RabbitMQ Stream' },
  rabbitmq_queue: { code: 'RB', color: '#FF6600', label: 'RabbitMQ Queue' },
  redis: { code: 'RD', color: '#D82C20', label: 'Redis Stream' },
  redis_set: { code: 'RD', color: '#D82C20', label: 'Redis Set' },
  mqtt: { code: 'MQ', color: '#660066', label: 'MQTT' },
  nats: { code: 'NA', color: '#27AAE1', label: 'NATS' },
  pubsub: { code: 'PS', color: '#4285F4', label: 'Google Pub/Sub' },
  kinesis: { code: 'KN', color: '#8C4FFF', label: 'AWS Kinesis' },
  pulsar: { code: 'PU', color: '#188FFF', label: 'Apache Pulsar' },
  s3: { code: 'S3', color: '#E25444', label: 'AWS S3' },
  's3-parquet': { code: 'S3', color: '#E25444', label: 'AWS S3 Parquet' },
  modbus: { code: 'MB', color: '#7B61FF', label: 'Modbus' },
  agent: { code: 'AG', color: '#7B61FF', label: 'Agent' },
  http: { code: 'HT', color: '#64748B', label: 'API / Webhook' },
  webhook: { code: 'HT', color: '#64748B', label: 'Webhook' },
  salesforce: { code: 'SF', color: '#00A1E0', label: 'Salesforce' },
  stdout: { code: 'IO', color: '#64748B', label: 'Stdout' },
  file: { code: 'FI', color: '#64748B', label: 'File' },
};

/** The look of a type; an unknown one gets its first two letters on grey. */
export function typeLook(type: string | undefined): TypeLook {
  const key = (type || '').toLowerCase();
  const known = LOOKS[key];
  if (known) return known;
  const letters = key.replace(/[^a-z0-9]/g, '').slice(0, 2).toUpperCase() || '?';
  return { code: letters, color: '#64748B', label: type || 'Unknown' };
}
