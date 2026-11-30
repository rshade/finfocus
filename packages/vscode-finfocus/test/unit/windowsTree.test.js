'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const { parseProcesses, descendants, stillRunning } = require('../integration/windowsTree');

// Shaped like run 46414472883: csrss.exe and wininit.exe name smss.exe pid
// 704, which exited at boot and which cmd.exe, started by finfocus, now holds.
const listing = JSON.stringify([
  { ProcessId: 720, ParentProcessId: 704, Name: 'csrss.exe', Created: '100' },
  { ProcessId: 816, ParentProcessId: 704, Name: 'wininit.exe', Created: '101' },
  { ProcessId: 936, ParentProcessId: 816, Name: 'services.exe', Created: '102' },
  { ProcessId: 8772, ParentProcessId: 5000, Name: 'finfocus.exe', Created: '134404683977371680' },
  { ProcessId: 7492, ParentProcessId: 8772, Name: 'pulumi.exe', Created: '134404683977371681' },
  { ProcessId: 704, ParentProcessId: 7492, Name: 'cmd.exe', Created: '134404683977371690' },
  { ProcessId: 5828, ParentProcessId: 8772, Name: 'finfocus-plugin-recorder.exe', Created: '134404683977371680' },
]);

test('a child older than the process now holding its parent pid is not a descendant', () => {
  const found = descendants(8772, parseProcesses(listing));
  assert.deepEqual([...found.keys()].sort((a, b) => a - b), [704, 5828, 7492]);
});

test('a child created at the same time as its parent is kept, with its creation time', () => {
  const found = descendants(8772, parseProcesses(listing));
  assert.deepEqual(found.get(5828), { name: 'finfocus-plugin-recorder.exe', created: 134404683977371680n });
});

test('a root that is not running has no descendants', () => {
  assert.equal(descendants(1, parseProcesses(listing)).size, 0);
});

test('a pid held by a newer process is not the process that was seen', () => {
  const rows = parseProcesses(listing);
  assert.equal(stillRunning(7492, 134404683977371681n, rows), true);
  assert.equal(stillRunning(7492, 134404683977371600n, rows), false);
  assert.equal(stillRunning(9999, 134404683977371681n, rows), false);
});

test('output that is not a listing throws instead of reading as no processes', () => {
  assert.throws(() => parseProcesses(''));
  assert.throws(() => parseProcesses('[]'));
  assert.deepEqual(parseProcesses('﻿{"ProcessId":4,"ParentProcessId":0,"Name":"System","Created":"0"}'), [
    { ProcessId: 4, ParentProcessId: 0, Name: 'System', Created: 0n },
  ]);
});
