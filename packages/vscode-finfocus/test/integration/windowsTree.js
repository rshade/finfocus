'use strict';

/**
 * The Windows process tree the real-CLI shutdown test checks. Windows has no
 * session, so the tree is walked by parent pid. Windows keeps a process's
 * parent pid after the parent exits and reuses pids, so a boot process such
 * as csrss.exe, whose parent (an smss.exe instance) exited long ago, names a
 * pid that a later process may hold. A child therefore counts only when it
 * was created no earlier than the process that holds its parent pid now.
 */

const childProcess = require('node:child_process');

const SCRIPT = [
  'Get-CimInstance Win32_Process | ForEach-Object {',
  '[pscustomobject]@{ ProcessId = $_.ProcessId; ParentProcessId = $_.ParentProcessId; Name = $_.Name;',
  'Created = [string]$(if ($_.CreationDate) { $_.CreationDate.ToFileTimeUtc() } else { 0 }) } }',
  '| ConvertTo-Json -Compress',
].join(' ');

/**
 * Rows from the listing's JSON, with `Created` as a BigInt FILETIME (0 when
 * Windows reports none). Throws on output that is not a listing.
 *
 * @param {string} json
 * @returns {{ProcessId: number, ParentProcessId: number, Name: string, Created: bigint}[]}
 */
function parseProcesses(json) {
  const rows = [].concat(JSON.parse(json.replace(/^﻿/, '')));
  if (rows.length === 0) throw new Error('the process listing is empty');
  return rows.map((row) => ({ ...row, Created: BigInt(row.Created) }));
}

/** Every Windows process; throws when PowerShell fails or prints no listing. */
function listProcesses() {
  const result = childProcess.spawnSync('powershell', ['-NoProfile', '-Command', SCRIPT], { encoding: 'utf8', maxBuffer: 64 * 1024 * 1024 });
  if (result.status !== 0) throw new Error(`the process listing failed (${result.status}): ${result.stderr}`);
  return parseProcesses(result.stdout ?? '');
}

/**
 * @param {number} root
 * @param {ReturnType<typeof parseProcesses>} rows
 * @returns {Map<number, {name: string, created: bigint}>}
 */
function descendants(root, rows) {
  const byPid = new Map(rows.map((row) => [row.ProcessId, row]));
  const found = new Map();
  if (!byPid.has(root)) return found;
  const queue = [root];
  while (queue.length > 0) {
    const parent = byPid.get(queue.shift());
    for (const row of rows) {
      if (row.ParentProcessId !== parent.ProcessId || found.has(row.ProcessId) || row.ProcessId === root) continue;
      if (row.Created < parent.Created) continue;
      found.set(row.ProcessId, { name: row.Name, created: row.Created });
      queue.push(row.ProcessId);
    }
  }
  return found;
}

/**
 * Whether the process created at `created` still holds `pid`.
 *
 * @param {number} pid
 * @param {bigint} created
 * @param {ReturnType<typeof parseProcesses>} rows
 */
function stillRunning(pid, created, rows) {
  return rows.some((row) => row.ProcessId === pid && row.Created === created);
}

module.exports = { parseProcesses, listProcesses, descendants, stillRunning };
