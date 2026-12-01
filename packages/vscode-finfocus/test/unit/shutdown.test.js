'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const { createShutdown } = require('../../src/shutdown');

function windowsShutdown(taskkillResult) {
  const calls = [];
  const tree = { taskkill: async (pid) => (calls.push(pid), taskkillResult), members: async () => [], killAll() {} };
  return { shutdown: createShutdown({ tree, platform: 'win32', confirmMs: 50 }), calls };
}

test('on Windows a stop ends the tree with taskkill and confirms once the process exits', async () => {
  const { shutdown, calls } = windowsShutdown(true);
  const result = await shutdown.stop({ pid: 7, exited: new Promise((r) => setTimeout(r, 5)), terminate() {} });
  assert.deepEqual(calls, [7]);
  assert.deepEqual(result, { confirmed: true, forced: true, survivors: [] });
});

test('on Windows a process that died on its own is confirmed although taskkill finds nothing', async () => {
  const { shutdown } = windowsShutdown(false);
  const result = await shutdown.stop({ pid: 7, exited: Promise.resolve(), terminate() {} });
  assert.equal(result.confirmed, true, 'the kill-on-close job already ended the descendants');
});

test('on Windows a live process that taskkill cannot end is not confirmed', async () => {
  const { shutdown } = windowsShutdown(false);
  const result = await shutdown.stop({ pid: 7, exited: new Promise(() => {}), terminate() {} });
  assert.deepEqual(result, { confirmed: false, forced: true, survivors: [7] });
});

test('a descendant missing from the first empty listing is still killed before the stop confirms', async () => {
  const listings = [[], [9], [], []];
  const killed = [];
  const tree = {
    members: async () => listings.shift() ?? [],
    killAll: (pids) => killed.push(...pids),
    taskkill: async () => false,
  };
  const shutdown = createShutdown({ tree, platform: 'darwin', graceMs: 20, confirmMs: 500 });
  const result = await shutdown.stop({ pid: 7, exited: Promise.resolve(), terminate() {}, owner: 'token' });
  assert.deepEqual(killed, [9]);
  assert.deepEqual(result, { confirmed: true, forced: true, survivors: [] });
  assert.deepEqual(listings, [], 'the confirmation took two empty listings after the kill');
});

test('a clean exit is confirmed after two empty listings without a kill', async () => {
  let listed = 0;
  const tree = {
    members: async () => (listed++, []),
    killAll: () => assert.fail('nothing to kill'),
    taskkill: async () => false,
  };
  const shutdown = createShutdown({ tree, platform: 'linux', confirmMs: 500 });
  assert.deepEqual(await shutdown.reap(7), { confirmed: true, forced: false, survivors: [] });
  assert.equal(listed, 2);
});
