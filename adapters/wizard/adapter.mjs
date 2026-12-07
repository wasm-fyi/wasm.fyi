#!/usr/bin/env node
// Lightweight CLI wrapper adapter for Wizard Research Engine (`wizeng`).
import { execFileSync } from 'node:child_process';
import readline from 'node:readline';

const modeArg = process.argv.find((a) => a.startsWith('--mode=')) || '--mode=jit';
const mode = modeArg.slice('--mode='.length);
const wizeng = process.env.WASMFYI_WIZENG || 'wizeng';
const modules = new Map();
const instances = new Map();
let nextM = 1, nextI = 1;

const rl = readline.createInterface({ input: process.stdin, crlfDelay: Infinity });
rl.on('line', (line) => {
	const t = line.trim();
	if (!t) return;
	let req;
	try { req = JSON.parse(t); } catch { return; }
	try {
		if (req.op === 'info') {
			process.stdout.write(JSON.stringify({ ok: true, id: 'wizard', version: 'git', backend: mode, kind: mode === 'jit' ? 'baseline-jit' : 'interpreter', capabilities: ['compile', 'instantiate', 'call'] }) + '\n');
		} else if (req.op === 'compile') {
			const id = 'm' + nextM++;
			modules.set(id, req.path);
			process.stdout.write(JSON.stringify({ ok: true, module_id: id, time_ns: 0 }) + '\n');
		} else if (req.op === 'instantiate') {
			const id = 'i' + nextI++;
			instances.set(id, modules.get(req.module_id));
			process.stdout.write(JSON.stringify({ ok: true, instance_id: id, time_ns: 0 }) + '\n');
		} else if (req.op === 'call') {
			const wasmPath = instances.get(req.instance_id);
			const samples = Math.max(1, req.samples || 1);
			const times = [];
			let last = '';
			for (let s = 0; s < samples; s++) {
				const t0 = process.hrtime.bigint();
				last = execFileSync(wizeng, [modeArg, '--print-result=true', `--invoke=${req.export}`, wasmPath, ...(req.args || []).map(String)], { encoding: 'utf8' }).trim();
				times.push(Number(process.hrtime.bigint() - t0));
			}
			// Wizard prints signed i32 (e.g. "-401536379") or "i32:-401536379"; normalize to unsigned.
			let norm = last.split(/\s+/).pop() || '0';
			if (norm.includes(':')) norm = norm.split(':').pop();
			if (/^-\d+$/.test(norm)) {
				const n = BigInt(norm);
				norm = (n >= -2147483648n ? (n & 0xffffffffn) : (n & 0xffffffffffffffffn)).toString();
			}
			process.stdout.write(JSON.stringify({ ok: true, first_ns: times[0], samples_ns: times, results: [norm] }) + '\n');
		} else if (req.op === 'drop') {
			process.stdout.write('{"ok":true}\n');
		} else if (req.op === 'quit') {
			process.stdout.write('{"ok":true}\n');
			process.exit(0);
		}
	} catch (e) {
		process.stdout.write(JSON.stringify({ ok: false, status: 'failed', error: String(e.message || e) }) + '\n');
	}
});
