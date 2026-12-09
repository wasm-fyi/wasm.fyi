#!/usr/bin/env node
// Minimal zero-dependency NDJSON-over-stdio adapter for V8 (via Node.js).
import fs from 'node:fs';
import readline from 'node:readline';

const backendArg = process.argv.find((a) => a.startsWith('--backend='));
const backend = backendArg ? backendArg.slice('--backend='.length) : 'default';

const modules = new Map();
const instances = new Map();
let nextModId = 1;
let nextInstId = 1;

function maxRssBytes() {
	// Node's process.resourceUsage().maxRSS is in KiB on both Linux and macOS.
	return process.resourceUsage().maxRSS * 1024;
}

function formatResult(val) {
	if (typeof val === 'bigint') return BigInt.asUintN(64, val).toString();
	if (typeof val === 'number') return String(val >>> 0);
	return String(val);
}

function handle(req) {
	switch (req.op) {
		case 'info': {
			const kind = backend === 'liftoff' ? 'baseline-jit' : backend === 'turbofan' ? 'jit' : 'tiered-jit';
			return {
				ok: true,
				id: 'v8',
				version: process.versions.v8,
				host_version: `node ${process.versions.node}`,
				backend,
				kind,
				rss_bytes: maxRssBytes(),
				capabilities: ['compile', 'instantiate', 'call', 'host_call'],
			};
		}
		case 'compile': {
			const bytes = fs.readFileSync(req.path);
			const t0 = process.hrtime.bigint();
			const mod = new WebAssembly.Module(bytes);
			const dt = Number(process.hrtime.bigint() - t0);
			const id = `m${nextModId++}`;
			modules.set(id, mod);
			return {
				ok: true,
				module_id: id,
				time_ns: dt,
				rss_bytes: maxRssBytes(),
			};
		}
		case 'instantiate': {
			const mod = modules.get(req.module_id);
			if (!mod) return { ok: false, status: 'failed', error: `unknown module ${req.module_id}` };
			const imports =
				req.imports === 'host_bench'
					? { env: { host_id: (x) => x | 0, host_add: (a, b) => (a + b) | 0 } }
					: {};
			const t0 = process.hrtime.bigint();
			const inst = new WebAssembly.Instance(mod, imports);
			const dt = Number(process.hrtime.bigint() - t0);
			const id = `i${nextInstId++}`;
			instances.set(id, inst);
			return {
				ok: true,
				instance_id: id,
				time_ns: dt,
				rss_bytes: maxRssBytes(),
			};
		}
		case 'call': {
			const inst = instances.get(req.instance_id);
			if (!inst) return { ok: false, status: 'failed', error: `unknown instance ${req.instance_id}` };
			const fn = inst.exports[req.export];
			if (typeof fn !== 'function') {
				return { ok: false, status: 'failed', error: `export "${req.export}" not found` };
			}
			const args = (req.args || []).map((a) => (typeof a === 'string' ? BigInt(a) : a));
			const samples = Math.max(1, req.samples || 1);
			const warmup = Math.max(0, req.warmup || 0);
			const repeat = Math.max(1, req.repeat || 1);

			let last;
			for (let w = 0; w < warmup; w++) {
				last = fn(...args);
			}

			const samplesNs = new Array(samples);
			let firstNs = 0;
			if (repeat === 1) {
				for (let s = 0; s < samples; s++) {
					const t0 = process.hrtime.bigint();
					last = fn(...args);
					const dt = Number(process.hrtime.bigint() - t0);
					if (s === 0) firstNs = dt;
					samplesNs[s] = dt;
				}
			} else {
				for (let s = 0; s < samples; s++) {
					const t0 = process.hrtime.bigint();
					for (let r = 0; r < repeat; r++) {
						last = fn(...args);
					}
					const dt = Number(process.hrtime.bigint() - t0);
					if (s === 0) firstNs = dt;
					samplesNs[s] = dt;
				}
			}

			const results = last === undefined ? [] : Array.isArray(last) ? last.map(formatResult) : [formatResult(last)];
			return {
				ok: true,
				first_ns: firstNs,
				samples_ns: samplesNs,
				rss_bytes: maxRssBytes(),
				results,
			};
		}
		case 'drop': {
			if (req.instance_id) instances.delete(req.instance_id);
			if (req.module_id) modules.delete(req.module_id);
			return { ok: true };
		}
		case 'quit':
			return { ok: true, _quit: true };
		default:
			return { ok: false, status: 'failed', error: `unknown op "${req.op}"` };
	}
}

const rl = readline.createInterface({ input: process.stdin, crlfDelay: Infinity });
rl.on('line', (line) => {
	const trimmed = line.trim();
	if (!trimmed) return;
	let res;
	try {
		res = handle(JSON.parse(trimmed));
	} catch (err) {
		res = { ok: false, status: 'failed', error: err instanceof Error ? err.message : String(err) };
	}
	const quit = Boolean(res._quit);
	if (quit) delete res._quit;
	process.stdout.write(JSON.stringify(res) + '\n');
	if (quit) process.exit(0);
});
