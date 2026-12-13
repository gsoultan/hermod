import { describe, expect, it } from 'vitest';
import {
  answerFieldName,
  answerFields,
  canContinue,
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
    expect(canContinue({ type: 'kafka' })).toBe(false);
    expect(canContinue(undefined)).toBe(false);
  });

  it('defaults the field the way the engine does', () => {
    expect(defaultAnswerField({ type: 'panmail' })).toBe('sent');
    expect(defaultAnswerField({ type: 'postgres' })).toBe('row');
    expect(defaultAnswerField({ type: 'http' })).toBe('answer');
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
  });
});
