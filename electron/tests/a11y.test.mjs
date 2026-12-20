import test from 'node:test';
import assert from 'node:assert/strict';
import { debounce } from '../renderer/a11y.js';

test('debounce coalesces rapid calls and supports cancel', async () => {
  const calls = [];
  const fn = debounce((val) => calls.push(val), 40);

  fn('a');
  fn('b');
  fn('c');
  assert.deepEqual(calls, []);

  await new Promise((resolve) => setTimeout(resolve, 65));
  assert.deepEqual(calls, ['c']);

  fn('d');
  fn.cancel();
  await new Promise((resolve) => setTimeout(resolve, 65));
  assert.deepEqual(calls, ['c']);
});

test('debounce flush invokes immediately and clears pending timer', async () => {
  const calls = [];
  const fn = debounce((val) => calls.push(val), 100);

  fn('pending');
  fn.flush('now');
  assert.deepEqual(calls, ['now']);

  await new Promise((resolve) => setTimeout(resolve, 120));
  assert.deepEqual(calls, ['now']);
});
