import { describe, expect, it } from 'vitest';
import {
  ANSWER_FIELD_TYPES,
  answerFieldName,
  answerFields,
  canContinue,
  previewsByWrite,
  defaultAnswerField,
  writtenFields,
} from '@/components/workflow/Sink/sinkAnswer';

// The editor must name the fields the engine passes on, or a step after a
// sink is set up against fields that never arrive.
describe('sink answers', () => {
  it('offers Continue only on the sinks that answer', () => {
    expect(canContinue({ type: 'panmail' })).toBe(true);
    expect(canContinue({ type: 'telegram' })).toBe(true);
    expect(canContinue({ type: 'postgres' })).toBe(true);
    expect(canContinue({ type: 'kafka' })).toBe(true);
    expect(canContinue({ type: 'slack' })).toBe(true);
    expect(canContinue({ type: 's3-parquet' })).toBe(true);
    // Every sink continues: stdout, SSE and WebSocket pass on the common fields only.
    expect(canContinue({ type: 'stdout' })).toBe(true);
    expect(canContinue({ type: 'sse' })).toBe(true);
    expect(canContinue({ type: 'pinecone' })).toBe(true);
    expect(canContinue({ type: '' })).toBe(false);
    expect(canContinue(undefined)).toBe(false);
  });

  it('says which previews write and roll back, as the engine does (previewedByWrite)', () => {
    for (const type of ['postgres', 'yugabyte', 'mysql', 'mariadb', 'mssql', 'oracle', 'sqlite']) {
      expect(previewsByWrite({ type }), type).toBe(true);
    }
    for (const type of ['mongodb', 'clickhouse', 'snowflake', 'kafka', 'panmail']) {
      expect(previewsByWrite({ type }), type).toBe(false);
    }
  });

  it('defaults the field the way the engine does', () => {
    expect(defaultAnswerField({ type: 'panmail' })).toBe('sent');
    expect(defaultAnswerField({ type: 'postgres' })).toBe('row');
    expect(defaultAnswerField({ type: 'http' })).toBe('response');
    expect(defaultAnswerField({ type: 'kafka' })).toBe('published');
    expect(defaultAnswerField({ type: 'salesforce' })).toBe('record');
    expect(defaultAnswerField({ type: 's3' })).toBe('stored');
    expect(defaultAnswerField({ type: 'stdout' })).toBe('answer');
    expect(answerFieldName({ answerField: '  receipt ' }, { type: 'panmail' })).toBe('receipt');
    expect(answerFieldName({ answerField: '' }, { type: 'postgres' })).toBe('row');
  });

  it('names what each channel and table answers', () => {
    expect(answerFields({ type: 'panmail', config: { channel: 'whatsapp' } })).toEqual(['message_id', 'status', 'deliveries']);
    expect(answerFields({ type: 'panmail' })).toEqual(['message_id', 'status']);
    expect(answerFields({
      type: 'postgres',
      config: { column_mappings: JSON.stringify([{ source_field: 'id', target_column: 'order_id' }, { target_column: 'status' }]) },
    })).toEqual(['order_id', 'status']);
    expect(writtenFields({ type: 'telegram' })).toEqual(['message_id', 'chat_id', 'date', 'written_at', 'attempts', 'duration_ms']);
    expect(answerFields({ type: 'kafka' })).toEqual(['topic', 'partition', 'offset']);
    expect(answerFields({ type: 'mysql' })).toEqual(['rows_affected', 'last_insert_id']);
    expect(answerFields({ type: 'slack' })).toEqual(['ts', 'channel']);
    expect(answerFields({ type: 'clickhouse' })).toEqual(['rows_affected']);
    expect(answerFields({ type: 'mqtt' })).toEqual(['topic', 'qos', 'message_id']);
    expect(answerFields({ type: 'milvus' })).toEqual(['inserted', 'id']);
    expect(writtenFields({ type: 'stdout' })).toEqual(['written_at', 'attempts', 'duration_ms']);
  });

  it('types every field a sink can answer with', () => {
    for (const type of [
      'slack', 'discord', 'kafka', 'mysql', 'http', 's3', 'salesforce', 'mongodb', 'fcm', 'smtp',
      'pinecone', 'milvus', 'clickhouse', 'cassandra', 'mqtt', 'redis', 'redis_set',
    ]) {
      for (const f of answerFields({ type })) {
        expect(ANSWER_FIELD_TYPES[f], `${type}.${f}`).toBeDefined();
      }
    }
  });
});
