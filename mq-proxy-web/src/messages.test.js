import test from 'node:test';
import assert from 'node:assert/strict';
import { messageRowCells, messageDetailFields } from './messages.js';

const MESSAGE = {
  sourceQueue: 'orders',
  messageId: 'ID:1',
  jmsType: 'OrderCreated',
  correlationId: 'corr-1',
  timestamp: '2026-12-03T10:00:00Z',
  body: '{"id":1}',
};

test('messageRowCells: the correlation ID sits between JMS Type and Timestamp', () => {
  assert.deepEqual(messageRowCells(MESSAGE), ['ID:1', 'OrderCreated', 'corr-1', '2026-12-03T10:00:00Z', '{"id":1}']);
});

test('messageRowCells: a missing or null correlation ID is blank', () => {
  assert.equal(messageRowCells({ ...MESSAGE, correlationId: null })[2], '');
  const { correlationId, ...withoutField } = MESSAGE;
  assert.equal(messageRowCells(withoutField)[2], '');
});

test('messageRowCells: the body preview is truncated', () => {
  assert.equal(messageRowCells({ ...MESSAGE, body: 'x'.repeat(100) })[4], 'x'.repeat(79) + '…');
});

test('messageDetailFields: the correlation ID follows JMS Type', () => {
  assert.deepEqual(messageDetailFields(MESSAGE, 'other'), [
    ['Queue', 'orders'],
    ['Message ID', 'ID:1'],
    ['JMS Type', 'OrderCreated'],
    ['Correlation ID', 'corr-1'],
    ['Timestamp', '2026-12-03T10:00:00Z'],
  ]);
});

test('messageDetailFields: blank correlation ID; the open queue stands in for an unset sourceQueue', () => {
  const fields = messageDetailFields({ ...MESSAGE, sourceQueue: '', correlationId: null }, 'fallback');
  assert.deepEqual(fields[0], ['Queue', 'fallback']);
  assert.deepEqual(fields[3], ['Correlation ID', '']);
});
