// Minimal NDJSON-over-stdio adapter for SpiderMonkey js shell.
const modules = new Map();
const instances = new Map();
let nextMod = 1;
let nextInst = 1;

function nowNs() {
	return Math.round(preciseNow() * 1e6);
}
const preciseNow = typeof dateNow === 'function' ? dateNow : () => performance.now();

function fmt(v) {
	if (typeof v === 'bigint') return BigInt.asUintN(64, v).toString();
	if (typeof v === 'number') return String(v >>> 0);
	return String(v);
}

for (;;) {
	const line = readline();
	if (line === null || line === undefined) break;
	const trimmed = line.trim();
	if (!trimmed) continue;
	let res;
	let quit = false;
	try {
		const req = JSON.parse(trimmed);
		if (req.op === 'info') {
			res = { ok: true, id: 'spidermonkey', version: '162.0', backend: 'default', kind: 'tiered-jit', capabilities: ['compile', 'instantiate', 'call', 'host_call'] };
		} else if (req.op === 'compile') {
			const bytes = read(req.path, 'binary');
			const t0 = nowNs();
			const mod = new WebAssembly.Module(bytes);
			const dt = Math.max(0, nowNs() - t0);
			const id = 'm' + nextMod++;
			modules.set(id, mod);
			res = { ok: true, module_id: id, time_ns: dt };
		} else if (req.op === 'instantiate') {
			const mod = modules.get(req.module_id);
			const imports = req.imports === 'host_bench' ? { env: { host_id: (x) => x | 0, host_add: (a, b) => (a + b) | 0 } } : {};
			const t0 = nowNs();
			const inst = new WebAssembly.Instance(mod, imports);
			const dt = Math.max(0, nowNs() - t0);
			const id = 'i' + nextInst++;
			instances.set(id, inst);
			res = { ok: true, instance_id: id, time_ns: dt };
		} else if (req.op === 'call') {
			const inst = instances.get(req.instance_id);
			const fn = inst.exports[req.export];
			const args = (req.args || []).map((a) => (typeof a === 'string' ? BigInt(a) : a));
			const samples = Math.max(1, req.samples || 1);
			const warmup = Math.max(0, req.warmup || 0);
			const repeat = Math.max(1, req.repeat || 1);
			let last;
			for (let w = 0; w < warmup; w++) last = fn(...args);
			const samplesNs = [];
			let firstNs = 0;
			for (let s = 0; s < samples; s++) {
				const t0 = nowNs();
				for (let r = 0; r < repeat; r++) last = fn(...args);
				const dt = Math.max(0, nowNs() - t0);
				if (s === 0) firstNs = dt;
				samplesNs.push(dt);
			}
			res = { ok: true, first_ns: firstNs, samples_ns: samplesNs, results: last === undefined ? [] : [fmt(last)] };
		} else if (req.op === 'drop') {
			if (req.instance_id) instances.delete(req.instance_id);
			if (req.module_id) modules.delete(req.module_id);
			res = { ok: true };
		} else if (req.op === 'quit') {
			res = { ok: true };
			quit = true;
		} else {
			res = { ok: false, status: 'failed', error: 'unknown op: ' + req.op };
		}
	} catch (e) {
		res = { ok: false, status: 'failed', error: String(e) };
	}
	print(JSON.stringify(res));
	if (quit) break;
}
