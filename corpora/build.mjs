#!/usr/bin/env node
/**
 * Build and verify all wasm.fyi Wasm 1.0 (MVP) corpora from source.
 *
 * Usage:
 *   node corpora/build.mjs                 # build WAT + new C suites + verify all .wasm (MVP + oracle)
 *   node corpora/build.mjs --rebuild-c     # also recompile all 102 kernels.c modules with clang
 *   node corpora/build.mjs --verify-only   # validate existing .wasm files only (no compiler needed)
 */
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { kernels, reference } from './oracles.mjs';

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const CORPORA_DIR = path.join(ROOT, 'corpora');
const WASM_DIR = path.join(CORPORA_DIR, 'wasm');
const SOURCES_DIR = path.join(CORPORA_DIR, 'sources');
const MANIFEST_PATH = path.join(CORPORA_DIR, 'manifest.json');

const args = new Set(process.argv.slice(2));
const verifyOnly = args.has('--verify-only');
const rebuildC = args.has('--rebuild-c') || args.has('--all');

function findClang() {
	const candidates = [
		process.env.WASMFYI_CLANG,
		'/opt/homebrew/opt/llvm/bin/clang',
		'/usr/local/opt/llvm/bin/clang',
		'clang',
	].filter(Boolean);
	for (const candidate of candidates) {
		try {
			const out = execFileSync(candidate, ['--version'], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'] });
			if (out.includes('clang') && !out.includes('Apple clang')) return candidate;
		} catch {}
	}
	return null;
}

function findWasmTools() {
	const candidate = process.env.WASMFYI_WASM_TOOLS || 'wasm-tools';
	try {
		execFileSync(candidate, ['--version'], { stdio: 'ignore' });
		return candidate;
	} catch {
		return null;
	}
}

const POLYBENCH_SPECS = [
	[1, 'polybench-gemm', 'Linear algebra', 'Dense matrix multiplication C = alpha*A*B + beta*C (PolyBench/C)', 48],
	[2, 'polybench-cholesky', 'Linear algebra', 'Symmetric positive-definite Cholesky factorization (PolyBench/C)', 40],
	[3, 'polybench-gramschmidt', 'Linear algebra', 'Modified Gram-Schmidt QR decomposition (PolyBench/C)', 40],
	[4, 'polybench-lu', 'Linear algebra', 'Dense LU matrix factorization without pivoting (PolyBench/C)', 48],
	[5, 'polybench-durbin', 'Linear algebra', 'Levinson-Durbin Toeplitz linear system solver (PolyBench/C)', 64],
	[6, 'polybench-trisolv', 'Linear algebra', 'Lower-triangular forward substitution solver (PolyBench/C)', 64],
	[7, 'polybench-adi', 'Stencils', 'Alternating Direction Implicit 2D PDE solver (PolyBench/C)', 32],
	[8, 'polybench-fdtd-2d', 'Stencils', '2D Finite-Difference Time-Domain electromagnetic stencil (PolyBench/C)', 40],
	[9, 'polybench-jacobi-2d', 'Stencils', '2D 5-point iterative Jacobi stencil (PolyBench/C)', 48],
	[10, 'polybench-seidel-2d', 'Stencils', '2D 9-point Gauss-Seidel iterative stencil (PolyBench/C)', 48],
	[11, 'polybench-floyd-warshall', 'Integer & graph algorithms', 'All-pairs shortest paths via Floyd-Warshall DP (PolyBench/C)', 48],
	[12, 'polybench-correlation', 'Statistics', 'Pearson correlation matrix computation (PolyBench/C)', 48],
	[13, 'polybench-deriche', 'Graphics & images', '2D recursive Deriche edge-detection image filter (PolyBench/C)', 48],
	[14, 'polybench-nussinov', 'Bioinformatics', 'RNA secondary-structure folding dynamic programming (PolyBench/C)', 48],
];

const CLASSIC_SPECS = [
	[1, 'raytrace', '3D & rendering', 'Recursive Whitted ray tracer: 4 spheres + checker plane, depth-4 reflections', 48],
	[2, 'nbody', 'Numerical arithmetic', 'Benchmarks-Game 5-body solar system leapfrog symplectic integrator', 4000],
	[3, 'fannkuch', 'Integer & graph algorithms', 'Benchmarks-Game fannkuch-redux permutation pancake-flip kernel', 8],
	[4, 'sha256', 'Hashing & cryptography', 'Standards-correct FIPS 180-4 SHA-256 over deterministic byte buffer', 32],
	[5, 'blake3', 'Hashing & cryptography', 'BLAKE3 7-round ChaCha-style cryptographic compression hash', 32],
	[6, 'xxhash64', 'Hashing & cryptography', 'XXH64 4-lane non-cryptographic high-throughput 64-bit hash', 32768],
	[7, 'chacha20', 'Hashing & cryptography', 'RFC 8439 ChaCha20 20-round ARX stream cipher encryption', 256],
	[8, 'qoi-encode', 'Graphics & images', 'Quite OK Image (QOI) lossless RGBA encoder over procedural frame', 96],
	[9, 'lz4-compress', 'Compression', 'Hash-table LZ4 block compressor over mixed repetitive/noisy bytes', 16384],
	[10, 'huffman-codec', 'Compression', 'Canonical Huffman tree construction and bit-length encoding', 16384],
	[11, 'json-parse', 'JSON & serialization', 'Streaming JSON tokenizer, key/string counter, and integer accumulator', 1024],
	[12, 'utf8-casefold', 'Text & parsing', 'UTF-8 multibyte decoder, validator, and Latin-1 case folding', 16384],
	[13, 'decimal-parse', 'Text & parsing', 'Fast decimal ASCII-to-IEEE-754 floating-point parser', 4096],
	[14, 'regex-nfa', 'Text & parsing', 'Bit-parallel Thompson NFA regular-expression matcher', 16384],
	[15, 'kissfft-radix2', 'Audio', 'Iterative Cooley-Tukey 1024-point radix-2 complex FFT', 8],
];

const REALWORLD_SPECS = [
	[1, 'net-http1-parse', 'Networking & protocols', 'HTTP/1.1 request line and case-insensitive header parser', 1024],
	[2, 'net-dns-decode', 'Networking & protocols', 'RFC 1035 DNS wire-format packet decoder with pointer compression', 2048],
	[3, 'net-ipv4-lpm', 'Networking & protocols', 'IPv4 CIDR longest-prefix-match binary radix trie routing lookups', 8192],
	[4, 'net-websocket-mask', 'Networking & protocols', 'RFC 6455 WebSocket payload XOR unmasking and checksum pass', 32768],
	[5, 'fin-orderbook-match', 'Finance & quant', 'Limit order book price-time priority matching engine', 8192],
	[6, 'fin-black-scholes', 'Finance & quant', 'European Black-Scholes option pricing with Abramowitz-Stegun normal CDF', 2048],
	[7, 'fin-monte-carlo-var', 'Finance & quant', 'Monte Carlo portfolio Value-at-Risk and Expected Shortfall simulation', 2048],
	[8, 'fin-ewma-volatility', 'Finance & quant', 'RiskMetrics EWMA rolling volatility and Bollinger breakout scanner', 16384],
	[9, 'dsp-kalman-1d', 'Signal processing & DSP', '1D Kalman state-estimation filter over noisy sensor trace', 16384],
	[10, 'dsp-goertzel-dtmf', 'Signal processing & DSP', '8-frequency Goertzel DTMF multi-tone detector bank', 512],
	[11, 'dsp-median-spike', 'Signal processing & DSP', 'Sliding 5-tap median impulse de-spiking signal filter', 16384],
	[12, 'dsp-hilbert-envelope', 'Signal processing & DSP', '15-tap FIR Hilbert transform analytic envelope extraction', 4096],
	[13, 'opt-knapsack-dp', 'Optimization & scheduling', '0/1 integer knapsack dynamic programming solver', 192],
	[14, 'opt-tsp-2opt', 'Optimization & scheduling', 'Traveling Salesman 2-opt local search heuristic over Euclidean cities', 64],
	[15, 'opt-interval-schedule', 'Optimization & scheduling', 'Weighted job interval scheduling via Shell sort and binary-search DP', 1024],
	[16, 'opt-bin-packing', 'Optimization & scheduling', 'Best-fit decreasing bin packing heuristic', 512],
	[17, 'web-html-tokenize', 'Web & browser engines', 'WHATWG-style HTML tag, attribute, and text state-machine tokenizer', 1024],
	[18, 'web-css-selector', 'Web & browser engines', 'Compound descendant CSS selector matching over a 2048-node DOM tree', 2048],
	[19, 'web-diff-myers', 'Web & browser engines', 'Myers O(ND) shortest edit-script sequence diff', 256],
	[20, 'web-lru-cache', 'Web & browser engines', 'Doubly-linked LRU cache with Zipf-skewed lookup/eviction traffic', 4096],
	[21, 'json-serialize', 'JSON & serialization', 'JSON stringification with control/quote escaping, nested objects, arrays, and signed integers', 1024],
	[22, 'cbor-roundtrip', 'JSON & serialization', 'RFC 8949 CBOR structured map/array/string/int serialize and deserialize round-trip', 1024],
	[23, 'protobuf-wire-codec', 'JSON & serialization', 'Protobuf v3 structured message serialize and deserialize with zigzag, submessages, and packed varints', 1024],
];

const MICRO_SPECS = [
	{
		id: 'micro/tiny-add', name: 'tiny-add', category: 'Calls & memory',
		description: 'Minimal two-argument addition module exercising fixed pipeline overhead',
		wat: 'sources/wat/tiny-add.wat', wasm: 'wasm/micro/tiny-add.wasm',
		export: 'add', args: [7, 5], expected: [12], kind: 'micro',
	},
	{
		id: 'micro/fib-rec', name: 'fib-rec', category: 'Calls & memory',
		description: 'Recursive Fibonacci(28) stressing call/return stack frame overhead',
		wat: 'sources/wat/fib-rec.wat', wasm: 'wasm/micro/fib-rec.wasm',
		export: 'fib', args: [28], expected: [317811], kind: 'micro',
	},
	{
		id: 'micro/memory-sum', name: 'memory-sum', category: 'Calls & memory',
		description: 'Sequential linear-memory load/store accumulation loop',
		wat: 'sources/wat/memory-sum.wat', wasm: 'wasm/micro/memory-sum.wasm',
		export: 'sum', args: [512], expected: [0], kind: 'micro',
	},
	{
		id: 'micro/memory-tree', name: 'memory-tree', category: 'Calls & memory',
		description: 'Recursive call tree with linear-memory load/store churn at every node',
		wat: 'sources/wat/memory-tree.wat', wasm: 'wasm/micro/memory-tree.wasm',
		export: 'run', args: [8, 24], expected: ['1145872061923292664'], resultType: 'i64', kind: 'micro',
	},
	{
		id: 'micro/dispatch-indirect', name: 'dispatch-indirect', category: 'Calls & memory',
		description: 'Dynamic call_indirect dispatch through a typed function table',
		wat: 'sources/wat/dispatch-indirect.wat', wasm: 'wasm/micro/dispatch-indirect.wasm',
		export: 'apply', args: [2, 6, 7], expected: [42], kind: 'micro',
	},
	{
		id: 'micro/many-funcs', name: 'many-funcs', category: 'Calls & memory',
		description: '300 small functions exercising per-function compilation and call chains',
		wat: 'sources/wat/many-funcs.wat', wasm: 'wasm/micro/many-funcs.wasm',
		export: 'run', args: [5], expected: [464], kind: 'micro',
	},
	{
		id: 'micro/linked-list', name: 'linked-list', category: 'Calls & memory',
		description: 'Singly-linked list construction and dependent-load pointer chasing (4096 nodes)',
		wat: 'sources/wat/linked-list.wat', wasm: 'wasm/micro/linked-list.wasm',
		export: 'sum', args: [4096], expected: [8386560], kind: 'micro',
	},
	{
		id: 'calls/host-to-wasm', name: 'host-to-wasm', category: 'Call latency',
		description: 'Repeated Host → Wasm → Host typed call boundary overhead',
		wat: 'sources/wat/host-to-wasm.wat', wasm: 'wasm/micro/host-to-wasm.wasm',
		export: 'call_id', args: [41], expected: [42], kind: 'call_host_to_wasm', imports: 'none',
	},
	{
		id: 'calls/wasm-to-host', name: 'wasm-to-host', category: 'Call latency',
		description: 'Wasm loop invoking an imported typed identity host function 1,000,000 times (Wasm → Host → Wasm)',
		wat: 'sources/wat/wasm-to-host.wat', wasm: 'wasm/micro/wasm-to-host.wasm',
		export: 'loop_host', args: [1000000], expected: [1000000], kind: 'call_wasm_to_host', imports: 'host_bench', iterations: 1000000,
	},
];

const existingManifest = fs.existsSync(MANIFEST_PATH) ? JSON.parse(fs.readFileSync(MANIFEST_PATH, 'utf8')) : null;
const existingById = new Map((existingManifest?.workloads ?? []).map((w) => [w.id, w]));

const wasmTools = findWasmTools();
if (!wasmTools && !verifyOnly) {
	console.error('error: wasm-tools is required to build and validate Wasm 1.0 modules');
	process.exit(1);
}

for (const dir of ['kernels', 'polybench', 'classic', 'realworld', 'micro']) {
	fs.mkdirSync(path.join(WASM_DIR, dir), { recursive: true });
}

function compileMVP(clang, srcFile, kindNum, outPath, maxMem = 4194304) {
	execFileSync(
		clang,
		[
			'--target=wasm32-unknown-unknown',
			'-mcpu=mvp',
			'--no-wasm-opt',
			'-mno-sign-ext',
			'-mno-nontrapping-fptoint',
			'-mno-bulk-memory',
			'-fno-builtin',
			'-ffp-contract=off',
			'-O3',
			'-fno-vectorize',
			'-fno-slp-vectorize',
			'-nostdlib',
			`-DKIND=${kindNum}`,
			'-Wl,--no-entry',
			'-Wl,--export=benchmark',
			'-Wl,--export-memory',
			`-Wl,--max-memory=${maxMem}`,
			'-Wl,--strip-all',
			srcFile,
			'-o',
			outPath,
		],
		{ stdio: 'inherit' },
	);
}

function nativeOracle(srcFile, kindNum, sizeArg) {
	const tmpBin = path.join(os.tmpdir(), `wasmfyi-oracle-${process.pid}-${kindNum}`);
	try {
		execFileSync('cc', ['-O2', '-ffp-contract=off', '-DNATIVE_CHECK', `-DKIND=${kindNum}`, srcFile, '-o', tmpBin], { stdio: 'pipe' });
		return execFileSync(tmpBin, [String(sizeArg)], { encoding: 'utf8' }).trim();
	} finally {
		fs.rmSync(tmpBin, { force: true });
	}
}

async function verifyWasm(wasmAbsPath, spec) {
	if (wasmTools) {
		try {
			execFileSync(wasmTools, ['validate', '--features=mvp', wasmAbsPath], { stdio: 'pipe' });
		} catch (err) {
			throw new Error(`Wasm 1.0 (MVP) validation FAILED for ${spec.id}: ${err.stderr?.toString() || err.message}`);
		}
	}
	const bytes = fs.readFileSync(wasmAbsPath);
	const mod = new WebAssembly.Module(bytes);
	const imports = spec.imports === 'host_bench' ? { env: { host_id: (x) => x | 0, host_add: (a, b) => (a + b) | 0 } } : {};
	const inst = new WebAssembly.Instance(mod, imports);
	const fn = inst.exports[spec.export];
	if (typeof fn !== 'function') throw new Error(`Export "${spec.export}" not found in ${spec.id}`);
	const callArgs = spec.args.map((a) => Number(a));
	const raw = fn(...callArgs);
	const got = typeof raw === 'bigint' ? BigInt.asUintN(64, raw).toString() : String(raw >>> 0);
	const expected = String(spec.expected[0]);
	if (got !== expected) {
		throw new Error(`Oracle mismatch for ${spec.id}: expected ${expected}, got ${got}`);
	}
	return { size: bytes.length, sha256: createHash('sha256').update(bytes).digest('hex') };
}

const clang = verifyOnly ? null : findClang();

// 1. Build WAT modules
if (!verifyOnly) {
	console.log(`Building ${MICRO_SPECS.length} WAT micro & call-latency modules...`);
	for (const spec of MICRO_SPECS) {
		execFileSync(wasmTools, ['parse', path.join(CORPORA_DIR, spec.wat), '-o', path.join(CORPORA_DIR, spec.wasm)], { stdio: 'inherit' });
	}
}

// 2. Optionally rebuild all 102 kernels.c
if (rebuildC && !verifyOnly) {
	if (!clang) throw new Error('LLVM clang with wasm32 target required');
	console.log(`Recompiling ${kernels.length} C kernels to pure Wasm 1.0...`);
	for (const k of kernels) {
		compileMVP(clang, path.join(SOURCES_DIR, 'kernels.c'), k.kind, path.join(WASM_DIR, 'kernels', `${k.id}.wasm`), 2359296);
	}
}

const workloads = [];
let totalBytes = 0;

// Helper for modular C suites (polybench, classic, realworld)
async function processCSuite(family, srcRel, specs) {
	const srcAbs = path.join(CORPORA_DIR, srcRel);
	for (const [kindNum, name, category, description, sizeArg] of specs) {
		const id = `${family}/${name}`;
		const wasmRel = `wasm/${family}/${name}.wasm`;
		const wasmAbs = path.join(CORPORA_DIR, wasmRel);
		const needCompile = !verifyOnly && (rebuildC || !fs.existsSync(wasmAbs));
		if (needCompile) {
			if (!clang) throw new Error(`LLVM clang with wasm32 target required to build ${id}`);
			compileMVP(clang, srcAbs, kindNum, wasmAbs, 8388608);
		}
		if (!fs.existsSync(wasmAbs)) throw new Error(`Missing ${wasmRel}`);
		const expectedVal = !verifyOnly && (needCompile || !existingById.has(id))
			? nativeOracle(srcAbs, kindNum, sizeArg)
			: existingById.get(id)?.expected?.[0] ?? nativeOracle(srcAbs, kindNum, sizeArg);
		const spec = {
			id,
			name,
			family,
			kind: family,
			category,
			description,
			wasm_version: '1.0',
			abi: 'core',
			imports: 'none',
			wasm: wasmRel,
			source: srcRel,
			source_define: `KIND=${kindNum}`,
			export: 'benchmark',
			args: [sizeArg],
			expected: [String(expectedVal)],
			license: 'MIT',
		};
		const info = await verifyWasm(wasmAbs, spec);
		spec.bytes = info.size;
		spec.sha256 = info.sha256;
		totalBytes += info.size;
		workloads.push(spec);
	}
}

console.log('Building/verifying all pure Wasm 1.0 (MVP) suites and checking exact reference oracles...');

// Kernels (102)
for (const k of kernels) {
	const wasmRel = `wasm/kernels/${k.id}.wasm`;
	const wasmAbs = path.join(CORPORA_DIR, wasmRel);
	if (!fs.existsSync(wasmAbs)) throw new Error(`Missing ${wasmRel}; run with --rebuild-c`);
	const expectedVal = String(reference(k.kind, k.size) >>> 0);
	const spec = {
		id: `kernels/${k.id}`, name: k.id, family: 'kernels', kind: 'kernel',
		category: k.category, description: k.description, wasm_version: '1.0',
		abi: 'core', imports: 'none', wasm: wasmRel, source: 'sources/kernels.c',
		source_define: `KIND=${k.kind}`, export: 'benchmark', args: [k.size],
		expected: [expectedVal], work_unit: k.unit, units_per_invocation: k.units(k.size), license: 'MIT',
	};
	const info = await verifyWasm(wasmAbs, spec);
	spec.bytes = info.size;
	spec.sha256 = info.sha256;
	totalBytes += info.size;
	workloads.push(spec);
}

// Restored PolyBench (14), Classic/Library (15), New Real-World Sections (20)
await processCSuite('polybench', 'sources/polybench.c', POLYBENCH_SPECS);
await processCSuite('classic', 'sources/classic.c', CLASSIC_SPECS);
await processCSuite('realworld', 'sources/realworld.c', REALWORLD_SPECS);

// Micro & Call Latency (9)
for (const m of MICRO_SPECS) {
	const wasmAbs = path.join(CORPORA_DIR, m.wasm);
	const spec = {
		id: m.id, name: m.name, family: m.id.split('/')[0], kind: m.kind,
		category: m.category, description: m.description, wasm_version: '1.0',
		abi: 'core', imports: m.imports || 'none', wasm: m.wasm, source: m.wat,
		export: m.export, args: m.args, expected: m.expected.map(String),
		...(m.resultType ? { result_type: m.resultType } : {}),
		...(m.iterations ? { iterations: m.iterations } : {}),
		license: 'MIT',
	};
	const info = await verifyWasm(wasmAbs, spec);
	spec.bytes = info.size;
	spec.sha256 = info.sha256;
	totalBytes += info.size;
	workloads.push(spec);
}

const categories = [...new Set(workloads.map((w) => w.category))].sort();
const manifest = {
	schema: 2,
	wasm_version: '1.0',
	mvp_validated: Boolean(wasmTools),
	generated_at: new Date().toISOString(),
	count: workloads.length,
	total_bytes: totalBytes,
	categories,
	workloads,
};

fs.writeFileSync(MANIFEST_PATH, JSON.stringify(manifest, null, 2) + '\n');
fs.writeFileSync(
	path.join(CORPORA_DIR, 'catalog.json'),
	JSON.stringify({ schema: 2, workloads: workloads.map((w) => ({ contractId: w.id, sha256: w.sha256 })) }, null, 2) + '\n',
);
console.log(
	`✓ Verified ${workloads.length} pure Wasm 1.0 (MVP) workloads (${(totalBytes / 1024).toFixed(1)} KiB total) across ${categories.length} categories → corpora/manifest.json`,
);
