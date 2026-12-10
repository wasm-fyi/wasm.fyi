#!/usr/bin/env node
/**
 * Unified benchmark capture runner for wasm.fyi (`just run`).
 *
 * Usage:
 *   just run <public|private|all> [options]
 *
 * Options:
 *   --runtime, --runtimes, -e <list>   Comma-separated runtimes/engines (default: all)
 *   --corpora, -c <selectors>          Corpus selectors (default: all)
 *   --from <YYYY-MM-DD>                Start date for history snapshots
 *   --to <YYYY-MM-DD>                  End date for history snapshots (default: today UTC)
 *   --backfill <interval>              Step or lookback interval: 1d, 3d, 1w, 2w, 1m, etc.
 *   --launches <N>                     Launches per workload (default: 10 public, 3 private)
 *   --iters <N>                        Iterations per launch (default: 10 public, 5 private)
 *   --scorp-dir <path>                 Path to scorp repo (default: ../scorp)
 *   --data-dir <path>                  Public data directory (default: data)
 *   --planned-minutes <N>              Lock hold estimate in minutes (default: 15)
 *   --no-lock                          Skip ~/benchmark-lock.py wrapper
 *   --dry-run                          Print commands without executing
 */
import { spawnSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const WASMFYI_BIN = path.join(ROOT, 'bin', 'wasmfyi');
const LOCK_SCRIPT = path.join(os.homedir(), 'benchmark-lock.py');

function usage(code = 0) {
  console.log(`Usage:
  just run <public|private|all> [options]

Options:
  --runtime, --runtimes, -e <a,b,c>  Comma-separated runtimes (default: all)
  --corpora, -c <sel>                Corpus selector(s) (default: all)
  --from <YYYY-MM-DD>                History range start date
  --to <YYYY-MM-DD>                  History range end date (default: today)
  --backfill <1d|1w|2w|1m|...>       Step between --from and --to, or lookback window if --from omitted
  --launches <N>                     Launches per workload
  --iters <N>                        Iterations per launch
  --scorp-dir <path>                 Path to private scorp repo (default: ../scorp)
  --data-dir <path>                  Public data output dir (default: data)
  --planned-minutes <N>              Benchmark lock hold estimate (default: 15)
  --no-lock                          Skip ~/benchmark-lock.py
  --dry-run                          Print planned commands without running`);
  process.exit(code);
}

const rawArgs = process.argv.slice(2);
let scope = 'all';
let runtimes = 'all';
let corpora = 'all';
let fromDate = null;
let toDate = null;
let backfill = null;
let launches = null;
let maxLaunches = 50;
let targetErr = 0.05;
let iters = null;
let scorpDir = '../scorp';
let dataDir = 'data';
let plannedMinutes = 15;
let useLock = true;
let dryRun = false;

for (let i = 0; i < rawArgs.length; i++) {
  const a = rawArgs[i];
  if (a === '-h' || a === '--help') usage(0);
  if (a === 'public' || a === 'private' || a === 'all') {
    scope = a;
    continue;
  }
  const next = () => {
    if (i + 1 >= rawArgs.length) {
      console.error(`error: missing value for ${a}`);
      process.exit(2);
    }
    return rawArgs[++i];
  };
  if (a === '--runtime' || a === '--runtimes' || a === '-e') runtimes = next();
  else if (a.startsWith('--runtime=')) runtimes = a.slice('--runtime='.length);
  else if (a.startsWith('--runtimes=')) runtimes = a.slice('--runtimes='.length);
  else if (a === '--corpora' || a === '-c') corpora = next();
  else if (a.startsWith('--corpora=')) corpora = a.slice('--corpora='.length);
  else if (a === '--from') fromDate = next();
  else if (a.startsWith('--from=')) fromDate = a.slice('--from='.length);
  else if (a === '--to') toDate = next();
  else if (a.startsWith('--to=')) toDate = a.slice('--to='.length);
  else if (a === '--backfill') backfill = next();
  else if (a.startsWith('--backfill=')) backfill = a.slice('--backfill='.length);
  else if (a === '--launches') launches = next();
  else if (a.startsWith('--launches=')) launches = a.slice('--launches='.length);
  else if (a === '--max-launches') maxLaunches = Number(next());
  else if (a.startsWith('--max-launches=')) maxLaunches = Number(a.slice('--max-launches='.length));
  else if (a === '--target-err') targetErr = Number(next());
  else if (a.startsWith('--target-err=')) targetErr = Number(a.slice('--target-err='.length));
  else if (a === '--iters') iters = next();
  else if (a.startsWith('--iters=')) iters = a.slice('--iters='.length);
  else if (a === '--scorp-dir') scorpDir = next();
  else if (a.startsWith('--scorp-dir=')) scorpDir = a.slice('--scorp-dir='.length);
  else if (a === '--data-dir') dataDir = next();
  else if (a.startsWith('--data-dir=')) dataDir = a.slice('--data-dir='.length);
  else if (a === '--planned-minutes') plannedMinutes = Number(next());
  else if (a === '--no-lock') useLock = false;
  else if (a === '--dry-run') dryRun = true;
  else {
    console.error(`error: unknown argument "${a}"`);
    usage(2);
  }
}

function parseIsoDate(s) {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(s)) {
    throw new Error(`Invalid date "${s}" (expected YYYY-MM-DD)`);
  }
  const [y, m, d] = s.split('-').map(Number);
  return new Date(Date.UTC(y, m - 1, d));
}

function fmtIsoDate(dt) {
  return dt.toISOString().slice(0, 10);
}

function parseDuration(spec) {
  const m = /^(\d+)([dwmy])$/i.exec(spec.trim());
  if (!m) {
    throw new Error(`Invalid --backfill interval "${spec}" (examples: 1d, 7d, 1w, 2w, 1m, 1y)`);
  }
  return { n: Number(m[1]), unit: m[2].toLowerCase() };
}

function stepDate(dt, dur, sign = 1) {
  const next = new Date(dt.getTime());
  const delta = dur.n * sign;
  if (dur.unit === 'd') next.setUTCDate(next.getUTCDate() + delta);
  else if (dur.unit === 'w') next.setUTCDate(next.getUTCDate() + delta * 7);
  else if (dur.unit === 'm') next.setUTCMonth(next.getUTCMonth() + delta);
  else if (dur.unit === 'y') next.setUTCFullYear(next.getUTCFullYear() + delta);
  return next;
}

function computeHistoryDates() {
  if (!fromDate && !toDate && !backfill) return [];
  const end = toDate ? parseIsoDate(toDate) : parseIsoDate(fmtIsoDate(new Date()));
  let start;
  let step;

  if (fromDate) {
    start = parseIsoDate(fromDate);
    step = backfill ? parseDuration(backfill) : { n: 1, unit: 'w' };
  } else {
    // Only --backfill (and optional --to): lookback window, default 1w step (or 1d if window <= 14d)
    const win = parseDuration(backfill);
    start = stepDate(end, win, -1);
    const spanDays = Math.round((end.getTime() - start.getTime()) / 86400000);
    step = spanDays <= 14 ? { n: 1, unit: 'd' } : { n: 1, unit: 'w' };
  }

  if (start > end) {
    throw new Error(`--from (${fmtIsoDate(start)}) is after --to (${fmtIsoDate(end)})`);
  }

  const dates = [];
  let cur = start;
  while (cur <= end && dates.length < 366) {
    dates.push(fmtIsoDate(cur));
    cur = stepDate(cur, step, 1);
  }
  return dates;
}

const historyDates = computeHistoryDates();
const scorpAbs = path.resolve(ROOT, scorpDir);

function execCommand(cmd, args, label) {
  const full = useLock && fs.existsSync(LOCK_SCRIPT)
    ? ['python3', [LOCK_SCRIPT, '--wait', '--planned-minutes', String(plannedMinutes), '--owner', label, '--', cmd, ...args]]
    : [cmd, args];

  const display = [full[0], ...full[1]].map((x) => (/\s/.test(x) ? JSON.stringify(x) : x)).join(' ');
  console.log(`$ ${display}`);
  if (dryRun) return;

  const res = spawnSync(full[0], full[1], { cwd: ROOT, stdio: 'inherit' });
  if (res.status !== 0) {
    process.exit(res.status ?? 1);
  }
}

function buildWasmfyiArgs({ corporaDirArg, outDataDir, defLaunches, defIters, defMaxLaunches }) {
  const a = ['run'];
  if (runtimes && runtimes !== 'all') a.push('-e', runtimes);
  if (corpora && corpora !== 'all') a.push('-c', corpora);
  a.push('--corpora-dir', corporaDirArg);
  a.push('--data', outDataDir);
  a.push('--launches', String(launches ?? defLaunches));
  a.push('--max-launches', String(defMaxLaunches ?? maxLaunches));
  a.push('--target-err', String(targetErr));
  a.push('--iters', String(iters ?? defIters));
  if (historyDates.length > 0) {
    a.push('--history-dates', historyDates.join(','));
  }
  return a;
}

if (historyDates.length > 0) {
  console.log(`==> History dates (${historyDates.length}): ${historyDates.join(', ')}`);
}

if (scope === 'public' || scope === 'all') {
  console.log(`==> [public] runtimes=${runtimes} corpora=${corpora}`);
  const wArgs = buildWasmfyiArgs({
    corporaDirArg: 'corpora',
    outDataDir: dataDir,
    defLaunches: 10,
    defIters: 10,
  });
  execCommand(WASMFYI_BIN, wArgs, `wasm.fyi: public (${runtimes})`);
}

if (scope === 'private' || scope === 'all') {
  const vaultPath = path.join(scorpAbs, 'vault', 'scorp.tar.gz.enc');
  const plainManifest = path.join(scorpAbs, 'manifest.json');
  const scorpOut = path.join(scorpAbs, 'results', 'wasmfyi-data');

  if (!fs.existsSync(vaultPath) && !fs.existsSync(plainManifest)) {
    console.error(`error: private scorp suite not found at ${scorpAbs} (expected vault/scorp.tar.gz.enc or manifest.json)`);
    process.exit(1);
  }
  if (!dryRun) fs.mkdirSync(scorpOut, { recursive: true });

  console.log(`==> [private/scorp] runtimes=${runtimes} corpora=${corpora} -> ${scorpOut}`);
  if (fs.existsSync(vaultPath)) {
    const wArgs = buildWasmfyiArgs({
      corporaDirArg: '{SCORP_DIR}',
      outDataDir: scorpOut,
      defLaunches: 1,
      defIters: 5,
      defMaxLaunches: 1,
    });
    const vaultScript = path.join(scorpAbs, 'scripts', 'vault.mjs');
    execCommand('node', [vaultScript, 'run', '--', WASMFYI_BIN, ...wArgs], `wasm.fyi: scorp (${runtimes})`);
  } else {
    const wArgs = buildWasmfyiArgs({
      corporaDirArg: scorpAbs,
      outDataDir: scorpOut,
      defLaunches: 1,
      defIters: 5,
      defMaxLaunches: 1,
    });
    execCommand(WASMFYI_BIN, wArgs, `wasm.fyi: scorp (${runtimes})`);
  }
}
