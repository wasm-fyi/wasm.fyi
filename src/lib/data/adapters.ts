import type { MarkerPattern, Runtime, SupportCode } from './types';

export interface AdapterBackendManifest {
	id: string;
	name: string;
	kind?: string;
	toolchain?: string;
	default?: boolean;
	args?: string[];
	description?: string;
	platforms?: string[];
	features?: Record<string, AdapterFeatureManifest>;
	interfaces?: Record<string, AdapterFeatureManifest>;
	notes?: string[];
}

export type DeclaredFeatureStatus =
	| 'default'
	| 'flag'
	| 'plugin'
	| 'partial'
	| 'in-progress'
	| 'unsupported'
	| 'not-planned'
	| 'na';

export interface AdapterFeatureManifest {
	status: DeclaredFeatureStatus | string;
	flag?: string;
	plugin?: string;
	tracking?: string;
	since?: string;
	note?: string;
}

export type EngineEcosystem = 'JS' | 'Go' | 'JVM' | 'Systems';
export type BindingEcosystem = EngineEcosystem | 'Python' | '.NET';

export interface AdapterBindingManifest {
	ecosystem: BindingEcosystem;
	name: string;
	mechanism?: string;
	url?: string;
}

export interface AdapterManifest {
	schema?: number;
	id: string;
	name: string;
	webassembly_org_name?: string;
	ecosystem?: EngineEcosystem;
	enabled?: boolean;
	language?: string;
	license?: string;
	repository?: string;
	website?: string;
	color?: string;
	platforms?: string[];
	backends?: AdapterBackendManifest[];
	bindings?: AdapterBindingManifest[];
	notes?: string[];
	features?: Record<string, AdapterFeatureManifest>;
	interfaces?: Record<string, AdapterFeatureManifest>;
}

const rawEngineManifests = import.meta.glob<AdapterManifest>('../../../engines/*/manifest.json', {
	eager: true,
	import: 'default'
});

const rawBackendManifests = import.meta.glob<Partial<AdapterBackendManifest>>('../../../engines/*/backends/*/backend.json', {
	eager: true,
	import: 'default'
});

/** CSS variable colors defined in app.css for theme-aware light/dark parity. */
const CSS_VAR_COLORS: Record<string, string> = {
	wasmtime: 'var(--rt-wasmtime)',
	wasmer: 'var(--rt-wasmer)',
	wazero: 'var(--rt-wazero)',
	v8: 'var(--rt-v8)',
	wago: 'var(--rt-wago)',
	wavm: 'var(--rt-wavm)',
	wasm2c: 'var(--rt-wasm2c)',
	w2c2: 'var(--rt-w2c2)'
};

/**
 * Legacy UI engine IDs emitted by compat_api.go mapEngineToUI for historical
 * compatibility. Any new adapter automatically uses `<adapter.id>-<backend.id>`.
 */
const CANONICAL_TO_UI: Record<string, string> = {
	'wasmtime-cranelift': 'wasmtime',
	'wazero-compiler': 'wazero',
	'wago-go': 'wago-go',
	'wago-railshot': 'wago-go',
	'v8-turbofan': 'v8',
	'v8-default': 'v8-default',
	'wasmi-interpreter': 'wasmi',
	'wasm3-interpreter': 'wasm3',
	'jsc-default': 'jsc-default',
	'jsc-omg': 'jsc',
	'spidermonkey-default': 'spidermonkey',
	'spidermonkey-ion': 'spidermonkey',
	'wasm2c-cc': 'wasm2c-gcc',
	'wasm2c-gcc': 'wasm2c-gcc',
	'wasm2c-clang': 'wasm2c-gcc',
	'w2c2-cc': 'w2c2-gcc',
	'w2c2-gcc': 'w2c2-gcc',
	'w2c2-clang': 'w2c2-gcc',
	'wasm2go-go': 'wasm2go',
	'wavm-llvm-jit': 'wavm',
	'wamr-interpreter': 'wamr',
	'wasmedge-interpreter': 'wasmedge',
	'chicory-interpreter': 'chicory',
	'chicory-compiler': 'chicory-jit',
	'graalwasm-truffle-jit': 'graalwasm',
	'chasm-interpreter': 'chasm',
	'submilli-interpreter': 'submilli',
	'wazy-compiler': 'wazy',
	'libwasm-interpreter': 'libwasm'
};

/** Legacy/historical engine IDs that may appear in older snapshots or test fixtures. */
const LEGACY_BACKEND_OVERRIDES: Record<string, { rt: string; backend: string; interp?: boolean; pattern?: MarkerPattern }> = {
	wago: { rt: 'wago', backend: 'go', interp: false, pattern: 'solid' },
	'wago-go': { rt: 'wago', backend: 'go', interp: false, pattern: 'solid' },
	'wago-tinygo': { rt: 'wago', backend: 'tinygo', interp: false, pattern: 'hollow' },
	'wago-main': { rt: 'wago', backend: 'go', interp: false, pattern: 'solid' },
	'wago-beta.11': { rt: 'wago', backend: 'go', interp: false, pattern: 'hollow' },
	'wago-beta.12': { rt: 'wago', backend: 'go', interp: false, pattern: 'solid' },
	'v8-default': { rt: 'v8', backend: 'default', interp: false, pattern: 'diagonal' },
	'jsc-default': { rt: 'jsc', backend: 'default', interp: false, pattern: 'hollow' },
	'spidermonkey-default': { rt: 'spidermonkey', backend: 'default', interp: false, pattern: 'hollow' },
	'wamr-llvm-jit': { rt: 'wamr', backend: 'llvm-jit', interp: false, pattern: 'diagonal' },
	'wasmedge-jit': { rt: 'wasmedge', backend: 'jit', interp: false, pattern: 'hollow' },
	'wizard-v3-int': { rt: 'wizard', backend: 'v3-interpreter', interp: true, pattern: 'diagonal' },
	'zwasm-aot': { rt: 'zwasm', backend: 'aot', interp: false, pattern: 'diagonal' },
	chicory: { rt: 'chicory', backend: 'interpreter', interp: true, pattern: 'solid' },
	'chicory-jit': { rt: 'chicory', backend: 'jvm-bytecode-compiler', interp: false, pattern: 'hollow' }
};

/** Display labels for legacy short backend names where historical UI labels differ slightly. */
const LEGACY_DISPLAY_LABEL: Record<string, string> = {
	'wasm2c-gcc': 'gcc',
	'w2c2-gcc': 'gcc',
	'wago-go': 'go',
	'wago-tinygo': 'tinygo',
	'wasmer-singlepass': 'singlepass-jit',
	'wasmer-cranelift': 'cranelift-jit',
	'wasmer-llvm': 'llvm-jit'
};

const PATTERN_ORDER: readonly MarkerPattern[] = ['solid', 'hollow', 'diagonal', 'split'];

export interface ResolvedEngineMeta {
	engine: string;
	rt: string;
	backendId: string;
	backendLabel: string;
	kind: string;
	interp: boolean;
	color: string;
	pattern: MarkerPattern;
	cliId?: string;
}

const adapterMap = new Map<string, AdapterManifest>();

function normalizeManifest(raw: AdapterManifest): AdapterManifest {
	return {
		...raw,
		id: raw.id.trim(),
		name: raw.name || raw.id,
		enabled: raw.enabled ?? true,
		backends: Array.isArray(raw.backends) ? raw.backends : [],
		platforms: Array.isArray(raw.platforms) ? raw.platforms : [],
		notes: Array.isArray(raw.notes) ? raw.notes : []
	};
}

// Collect per-backend definitions from engines/<id>/backends/<be>/backend.json.
const backendByRelPath = new Map<string, Partial<AdapterBackendManifest>>();
const backendOverridesByEngine = new Map<string, Map<string, Partial<AdapterBackendManifest>>>();
for (const [path, ov] of Object.entries(rawBackendManifests)) {
	const m = path.match(/engines\/([^/]+)\/(.+)$/);
	if (!m || !ov) continue;
	const [, engId, relPath] = m;
	const dirMatch = relPath.match(/^backends\/([^/]+)\/backend\.json$/);
	const beId = ov.id || dirMatch?.[1] || relPath.replace(/\.json$/, '');
	const normalizedOv = { ...ov, id: beId };
	backendByRelPath.set(`${engId}/${relPath}`, normalizedOv);
	let map = backendOverridesByEngine.get(engId);
	if (!map) {
		map = new Map();
		backendOverridesByEngine.set(engId, map);
	}
	map.set(beId, normalizedOv);
}

// Load engine manifests from engines/*/manifest.json + linked engines/*/backends/*/backend.json.
for (const manifest of Object.values(rawEngineManifests)) {
	if (!manifest?.id) continue;
	const ovMap = backendOverridesByEngine.get(manifest.id);
	const rawBackends = (manifest.backends ?? []) as unknown as Array<string | AdapterBackendManifest>;
	const backends: AdapterBackendManifest[] = [];
	let explicitOrder = false;

	for (const entry of rawBackends) {
		if (typeof entry === 'string') {
			const cleanRel = entry.replace(/^\.\//, '');
			const linked = backendByRelPath.get(`${manifest.id}/${cleanRel}`);
			if (linked?.id && !backends.some((b) => b.id === linked.id)) {
				backends.push({ id: linked.id, name: linked.name || linked.id, ...linked });
				explicitOrder = true;
			}
		} else if (entry && typeof entry === 'object' && entry.id) {
			const ov = ovMap?.get(entry.id);
			backends.push(
				ov
					? {
							...entry,
							...ov,
							name: ov.name || entry.name,
							kind: ov.kind || entry.kind,
							toolchain: ov.toolchain || entry.toolchain,
							description: ov.description || entry.description,
							platforms: ov.platforms?.length ? ov.platforms : entry.platforms,
							features: ov.features ? { ...(entry.features ?? {}), ...ov.features } : entry.features,
							interfaces: ov.interfaces ? { ...(entry.interfaces ?? {}), ...ov.interfaces } : entry.interfaces,
							notes: ov.notes?.length ? ov.notes : entry.notes
						}
					: entry
			);
		}
	}
	if (ovMap) {
		for (const [beId, ov] of ovMap) {
			if (!backends.some((b) => b.id === beId)) {
				backends.push({ id: beId, name: ov.name || beId, ...ov });
			}
		}
	}
	if (!explicitOrder) {
		backends.sort((a, b) => Number(Boolean(b.default)) - Number(Boolean(a.default)) || a.id.localeCompare(b.id));
	}

	// Derive engine-level defaults from the default backend when manifest.json delegates them to backend.json.
	const defBe = backends.find((b) => b.default) ?? backends[0];
	const platforms = manifest.platforms?.length ? manifest.platforms : defBe?.platforms ?? [];
	const notes = manifest.notes?.length ? manifest.notes : defBe?.notes ?? [];
	const interfaces =
		manifest.interfaces && Object.keys(manifest.interfaces).length
			? manifest.interfaces
			: defBe?.interfaces ?? {};
	const baseFeatures =
		manifest.features && Object.keys(manifest.features).length
			? manifest.features
			: defBe?.features ?? {};
	const mergedFeats = { ...baseFeatures, ...interfaces };

	adapterMap.set(
		manifest.id,
		normalizeManifest({
			...manifest,
			platforms,
			notes,
			backends,
			interfaces,
			features: mergedFeats
		})
	);
}

export function declaredFeature(rt: string, featureId: string, backendId?: string): AdapterFeatureManifest | undefined {
	const ad = adapterMap.get(rt);
	if (!ad) return undefined;
	if (backendId) {
		const beNorm = backendId.toLowerCase();
		const be = (ad.backends ?? []).find(
			(b) => b.id.toLowerCase() === beNorm || beNorm.startsWith(b.id.toLowerCase() + '-')
		);
		const beDecl = be?.features?.[featureId] ?? be?.interfaces?.[featureId];
		if (beDecl) return beDecl;
	}
	return ad.features?.[featureId] ?? ad.interfaces?.[featureId];
}

function deterministicColor(key: string): string {
	let hash = 0;
	for (const ch of key) hash = (Math.imul(hash, 31) + ch.charCodeAt(0)) >>> 0;
	return `hsl(${hash % 360} 65% 60%)`;
}

export function adapterColor(adapterId: string): string {
	if (Object.hasOwn(CSS_VAR_COLORS, adapterId)) return CSS_VAR_COLORS[adapterId];
	const ad = adapterMap.get(adapterId);
	if (ad?.color) return ad.color;
	return deterministicColor(adapterId);
}

export function uiEngineIdFor(adapterId: string, backendId: string): string {
	const canonical = `${adapterId}-${backendId}`;
	return CANONICAL_TO_UI[canonical] ?? canonical;
}

function orderedBackends(ad: AdapterManifest): AdapterBackendManifest[] {
	const list = [...(ad.backends ?? [])];
	// Put default backend first so it always receives the 'solid' marker pattern.
	list.sort((a, b) => Number(Boolean(b.default)) - Number(Boolean(a.default)));
	return list;
}

function kindToExecLabel(kind?: string): string {
	const k = (kind || '').toLowerCase();
	if (k === 'interpreter') return 'Interpreter';
	if (k === 'aot') return 'AOT';
	if (k.includes('jit')) return 'JIT';
	return 'Compiler';
}

function platformsToArch(platforms?: string[]): string[] {
	const arches = new Set<string>();
	for (const p of platforms ?? []) {
		const arch = p.split('/')[1]?.toLowerCase();
		if (arch === 'arm64' || arch === 'aarch64') arches.add('ARM64');
		else if (arch === 'amd64' || arch === 'x86_64' || arch === 'x64') arches.add('AMD64');
		else if (arch) arches.add(arch);
	}
	return arches.size ? [...arches] : ['AMD64', 'ARM64'];
}

function deriveWasi(features?: Record<string, AdapterFeatureManifest>): string {
	if (!features) return 'not measured';
	const p1 = features['wasi-p1']?.status;
	const p2 = features['wasi-p2']?.status;
	const p3 = features['wasi-p3']?.status;
	const fmtVer = (ver: string, st?: string) => {
		if (st === 'default') return ver;
		if (st === 'plugin') return `${ver} (plugin)`;
		if (st === 'flag') return `${ver} (flag)`;
		if (st === 'partial') return `${ver} (partial)`;
		if (st === 'in-progress') return `${ver} (in progress)`;
		return null;
	};
	const parts = [fmtVer('0.1', p1), fmtVer('0.2', p2), fmtVer('0.3', p3)].filter((x): x is string => Boolean(x));
	if (parts.length) return parts.join(' · ');
	if ((p1 === 'unsupported' || p1 === 'not-planned') && (p2 === 'unsupported' || p2 === 'not-planned')) return '—';
	return 'not measured';
}

function deriveComponentModel(features?: Record<string, AdapterFeatureManifest>): SupportCode {
	const st = features?.['component-model']?.status;
	if (st === 'default') return 'y';
	if (st === 'flag' || st === 'plugin') return 'f';
	if (st === 'partial' || st === 'in-progress') return 'p';
	if (st === 'unsupported') return 'n';
	if (st === 'not-planned' || st === 'na') return '-';
	return '?';
}

export function adapterToRuntime(ad: AdapterManifest): Runtime {
	const backends = orderedBackends(ad);
	const exec = [...new Set(backends.map((b) => kindToExecLabel(b.kind)))];
	const tiers = backends.map((b) => b.name || b.id).join(' · ') || 'WebAssembly runtime';
	const repo = (ad.repository || '').replace(/^https?:\/\//, '');
	const lang = ad.language || 'Other';
	return {
		id: ad.id,
		name: ad.name || ad.id,
		lang,
		exec: exec.length ? exec : ['Compiler'],
		tiers,
		arch: platformsToArch(ad.platforms),
		wasi: deriveWasi(ad.features),
		cm: deriveComponentModel(ad.features),
		repo,
		website: ad.website || undefined,
		lic: ad.license || 'not reviewed',
		rel: 'not collected',
		size: 'not measured',
		embed: [lang],
		notes: [...(ad.notes ?? [])]
	};
}

/** Merge live adapter manifests returned by the Go server (/api/summary or /api/v1/engines.json). */
export function mergeAdapterManifests(manifests: readonly AdapterManifest[]): AdapterManifest[] {
	const added: AdapterManifest[] = [];
	for (const raw of manifests) {
		if (!raw?.id) continue;
		const prev = adapterMap.get(raw.id);
		const prevBackends = new Map((prev?.backends ?? []).map((b) => [b.id, b]));
		const mergedBackends = (raw.backends?.length ? raw.backends : prev?.backends ?? []).map((b) => {
			const pb = prevBackends.get(b.id);
			if (!pb) return b;
			return {
				...pb,
				...b,
				toolchain: b.toolchain || pb.toolchain,
				platforms: b.platforms?.length ? b.platforms : pb.platforms,
				features: b.features && Object.keys(b.features).length ? b.features : pb.features,
				interfaces: b.interfaces && Object.keys(b.interfaces).length ? b.interfaces : pb.interfaces,
				notes: b.notes?.length ? b.notes : pb.notes
			};
		});
		const normalized = normalizeManifest({
			...prev,
			...raw,
			backends: mergedBackends,
			bindings: raw.bindings?.length ? raw.bindings : prev?.bindings,
			interfaces: raw.interfaces && Object.keys(raw.interfaces).length ? raw.interfaces : prev?.interfaces,
			features: {
				...(prev?.features ?? {}),
				...(prev?.interfaces ?? {}),
				...(raw.features ?? {}),
				...(raw.interfaces ?? {})
			}
		});
		adapterMap.set(normalized.id, normalized);
		if (!prev) added.push(normalized);
	}
	return added;
}

export function allAdapters(): AdapterManifest[] {
	return [...adapterMap.values()].sort((a, b) => a.id.localeCompare(b.id));
}

const BUILD_HIDE_WAGO = import.meta.env.VITE_HIDE_WAGO_UI === '1';

export const hideWagoInUI = (): boolean =>
	BUILD_HIDE_WAGO || (typeof window !== 'undefined' && window.location.hostname === 'wasm.fyi');

export function enabledAdapters(): AdapterManifest[] {
	return allAdapters().filter((a) => a.enabled !== false && !(a.id === 'wago' && hideWagoInUI()));
}

export function getAdapter(id: string): AdapterManifest | undefined {
	return adapterMap.get(id);
}

/** All UI engine IDs declared by enabled adapters (plus legacy historical aliases needed by tests/compat). */
export function plannedEngineIds(): string[] {
	const ids = new Set<string>();
	for (const ad of allAdapters()) {
		for (const be of orderedBackends(ad)) {
			ids.add(uiEngineIdFor(ad.id, be.id));
		}
	}
	// Legacy aliases that may exist in historical snapshots or baked tests.
	for (const legacy of ['wago', 'wago-go', 'wago-tinygo', 'wasmedge-jit', 'wamr-llvm-jit', 'wizard-v3-int', 'chicory', 'chicory-jit']) {
		ids.add(legacy);
	}
	return [...ids];
}

/** Resolve any UI or canonical engine ID into full runtime/backend/marker metadata. */
export function resolveEngineMeta(engine: string): ResolvedEngineMeta {
	// 1. Check exact match against every declared adapter + backend (both canonical and UI-mapped IDs).
	for (const ad of adapterMap.values()) {
		const backends = orderedBackends(ad);
		// Deduplicate UI IDs per adapter to assign distinct marker patterns cleanly.
		const uiPattern = new Map<string, MarkerPattern>();
		let pIdx = 0;
		for (const be of backends) {
			const uiId = uiEngineIdFor(ad.id, be.id);
			if (!uiPattern.has(uiId)) {
				uiPattern.set(uiId, PATTERN_ORDER[Math.min(pIdx, PATTERN_ORDER.length - 1)]);
				pIdx++;
			}
		}
		for (const be of backends) {
			const canonical = `${ad.id}-${be.id}`;
			const uiId = uiEngineIdFor(ad.id, be.id);
			if (engine === uiId || engine === canonical) {
				const pattern = LEGACY_BACKEND_OVERRIDES[engine]?.pattern ?? uiPattern.get(uiId) ?? 'solid';
				const label = LEGACY_DISPLAY_LABEL[engine] ?? be.id;
				const interp = (be.kind || '').toLowerCase() === 'interpreter' || /interp/i.test(be.id);
				return {
					engine,
					rt: ad.id,
					backendId: be.id,
					backendLabel: label,
					kind: be.description || be.name || be.kind || '',
					interp,
					color: adapterColor(ad.id),
					pattern,
					cliId: canonical
				};
			}
		}
	}

	// 2. Check legacy/historical alias table.
	if (Object.hasOwn(LEGACY_BACKEND_OVERRIDES, engine)) {
		const leg = LEGACY_BACKEND_OVERRIDES[engine];
		return {
			engine,
			rt: leg.rt,
			backendId: leg.backend,
			backendLabel: LEGACY_DISPLAY_LABEL[engine] ?? leg.backend,
			kind: leg.interp ? 'interpreter' : '',
			interp: Boolean(leg.interp),
			color: adapterColor(leg.rt),
			pattern: leg.pattern ?? 'solid'
		};
	}

	// 3. Prefix match against a known adapter (e.g. `<adapter>-<new-backend>` or `wago-pr906`).
	let bestAdapter: AdapterManifest | undefined;
	for (const ad of adapterMap.values()) {
		if (engine === ad.id || engine.startsWith(ad.id + '-')) {
			if (!bestAdapter || ad.id.length > bestAdapter.id.length) bestAdapter = ad;
		}
	}
	if (bestAdapter) {
		const suffix = engine === bestAdapter.id ? (orderedBackends(bestAdapter)[0]?.id ?? '') : engine.slice(bestAdapter.id.length + 1);
		const matchedBe = bestAdapter.backends?.find((b) => b.id === suffix);
		const interp = matchedBe ? (matchedBe.kind || '').toLowerCase() === 'interpreter' : /interp|int\b/i.test(suffix);
		return {
			engine,
			rt: bestAdapter.id,
			backendId: suffix,
			backendLabel: suffix,
			kind: matchedBe?.description || matchedBe?.name || '',
			interp,
			color: adapterColor(bestAdapter.id),
			pattern: engine === bestAdapter.id ? 'solid' : 'hollow',
			cliId: matchedBe ? `${bestAdapter.id}-${matchedBe.id}` : undefined
		};
	}

	// 4. Completely unknown engine (e.g. brand-new runtime not yet in adapterMap): parse `<rt>-<backend>` gracefully.
	const clean = engine.replace(/-gcc$/, '');
	const dash = clean.indexOf('-');
	const rt = dash > 0 ? clean.slice(0, dash) : clean;
	const be = dash > 0 ? clean.slice(dash + 1) : '';
	const interp = /interp/i.test(be);
	return {
		engine,
		rt,
		backendId: be,
		backendLabel: be,
		kind: '',
		interp,
		color: deterministicColor(rt),
		pattern: be && interp ? 'hollow' : 'solid'
	};
}

/** Build the CLI engine alias lookup map (CLI ID <-> UI engine ID) dynamically from adapters. */
export function buildCliEngineRegistry(legacyAliases: Record<string, string>): {
	registry: Record<string, string>;
	reverse: Record<string, string>;
} {
	const registry: Record<string, string> = { ...legacyAliases };
	for (const ad of adapterMap.values()) {
		for (const be of ad.backends ?? []) {
			const cliId = `${ad.id}-${be.id}`;
			const uiId = uiEngineIdFor(ad.id, be.id);
			if (!registry[cliId]) registry[cliId] = uiId;
		}
	}
	const reverse: Record<string, string> = {};
	for (const [cliId, uiId] of Object.entries(registry)) {
		// Prefer legacyAliases entries first (they come first in registry) when reversing UI -> CLI.
		if (!reverse[uiId]) reverse[uiId] = cliId;
	}
	return { registry, reverse };
}

/** Ecosystem bucket derived directly from engines/<id>/engine.json (`ecosystem`, then `language`). */
export function adapterPlatformBucket(rt: string): EngineEcosystem {
	const k = rt.toLowerCase().replace(/\s+/g, '');
	const base = k.split('-')[0];
	const ad = adapterMap.get(k) ?? adapterMap.get(base);
	if (ad) {
		if (ad.ecosystem) return ad.ecosystem;
		const jsBuiltins = ad.features?.['js-string-builtins']?.status;
		const jspi = ad.features?.['jspi']?.status;
		const isJsActive = (s?: string) => Boolean(s && s !== 'na' && s !== 'not-planned' && s !== 'unsupported');
		if (isJsActive(jsBuiltins) || isJsActive(jspi)) return 'JS';
		const lang = (ad.language || '').toLowerCase();
		if (lang === 'go') return 'Go';
		if (lang === 'java' || lang === 'kotlin' || lang.includes('jvm')) return 'JVM';
		return 'Systems';
	}
	return 'Systems';
}
