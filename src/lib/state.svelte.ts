import {emptyRuntimeFilters, filterRuntimes, parseRuntimeFilters, type RuntimeFilters} from './runtime-filters';
import { hideWagoInUI } from './data/adapters';
import {runtimeFilterRows} from './runtime-filter-data';
import {datasetView} from './api/view.svelte';
import {engineOrder} from './engine-order.svelte';
// Global UI state. Filters are URL-backed: scope keys (machine, snapshot,
// runtimes) persist across pages; page keys reset to their defaults when a
// URL omits them, so any view can be shared by copying the address bar.
import { featureSupport, type WasmSpec } from './feature-support.svelte';
import { formatMachineParam, parseMachineParam } from './api/machine-label';
import { CFG, execOf, langOf, type Exec } from './data/runtimes';
import { viewData } from './view-data';
import { comparisonBaseline } from './comparison-baseline';
const defaultConfig=CFG.find(c=>viewData.hosts.m1.configurations[c.id]||viewData.hosts.m2.configurations[c.id])?.id||'A';
import { SNAPS } from './data/snapshot';
import type { CfgId, MachineId, MetricKey, OtMetricKey, OvKey } from './data/types';
import type { CorpusVisibility, Scope } from './model';

export type Drawer =
	| { type: 'cell'; b: string; c: CfgId; m: MetricKey; cf: number; caseLabel?: string; back?: { drawer: Drawer; label: string } }
	| { type: 'feature'; fam: string; c: CfgId; m: 'steady' | 'compile' | 'rss'; peers: CfgId[] }
	| { type: 'support'; fam: string; c: CfgId; channel: 'stable' | 'development'; peers: CfgId[] }
	| { type: 'aggregate'; c: CfgId; group: 'lat' | 'mem'; col: number }
	| { type: 'compat'; fam: string; cid: CfgId; kid?: number }
	| { type: 'profile'; rt: string; c?: CfgId }
	| { type: 'workload'; b: string };

type Codec<T> = { param: string; def: T; parse: (s: string) => T | undefined; ser: (v: T) => string };

const str = <T extends string>(param: string, def: T, allowed?: readonly T[]): Codec<T> => ({
	param,
	def,
	parse: (s) => (!allowed || allowed.includes(s as T) ? (s as T) : undefined),
	ser: (v) => v
});
const int = (param: string, def: number, lo: number, hi: number): Codec<number> => ({
	param,
	def,
	parse: (s) => {
		const n = Number(s);
		return Number.isInteger(n) && n >= lo && n <= hi ? n : undefined;
	},
	ser: String
});
const num = (param: string, def: number, lo: number, hi: number): Codec<number> => ({
	param,
	def,
	parse: (s) => {
		const n = Number(s);
		return Number.isFinite(n) && n >= lo && n <= hi ? n : undefined;
	},
	ser: String
});
const bool = (param: string): Codec<boolean> => ({
	param,
	def: false,
	parse: (s) => s === '1',
	ser: (v) => (v ? '1' : '0')
});
const nullable = (param: string): Codec<string | null> => ({
	param,
	def: null,
	parse: (s) => s || null,
	ser: (v) => v ?? ''
});

const configIds = () => CFG.map((c) => c.id);
const isCfg = (s: string): s is CfgId => (configIds() as string[]).includes(s) || /^engine:[a-z0-9][a-z0-9._-]{0,127}$/.test(s);

/** Hidden runtimes, serialized as the list of *shown* config ids so the default is empty. */
const hideCodec: Codec<Partial<Record<CfgId, boolean>>> = {
	param: 'rt',
	def: {},
	parse: (s) => {
		const on = s.split(',').filter(isCfg);
		if (!on.length) return undefined;
		return Object.fromEntries([...new Set([...configIds(), ...on])].map((id) => [id, !on.includes(id)]));
	},
	ser: (v) => [...new Set([...configIds(),...Object.keys(v).filter(isCfg)])].filter((id) => !v[id]).join(',')
};
const sortCodec: Codec<{ id: CfgId; dir: 1 | -1 } | null> = {
	param: 'sort',
	def: null,
	parse: (s) => {
		const desc = s.startsWith('-');
		const id = desc ? s.slice(1) : s;
		return isCfg(id) ? { id, dir: desc ? -1 : 1 } : undefined;
	},
	ser: (v) => (v ? (v.dir < 0 ? '-' : '') + v.id : '')
};
const memSelCodec: Codec<CfgId[]> = {
	param: 'cfgs',
	def: ['A', 'C', 'F'],
	parse: (s) => s.split(',').filter(isCfg).slice(-3),
	ser: (v) => v.join(',')
};

const OT_KEYS = ['exec', 'e2e', 'compile', 'inst', 'startup', 'first', 'callTotal', 'hostWasm', 'wasmHostLoop', 'mem', 'cov', 'conf'] as const;
const METRICS = ['compile', 'rssCompile', 'inst', 'rssInst', 'first', 'steady', 'rss'] as const;

/** Each URL-backed field: its codec and the routes it belongs to (`*` = scope, every route). */
const FIELDS = {
	runtimeFilters: { codec: {param:'filter',def:emptyRuntimeFilters(),parse:parseRuntimeFilters,ser:JSON.stringify} as Codec<RuntimeFilters>, routes:'*' },
	mainPassRate: { codec: int('pass', 100, 0, 100), routes: '*' },
	mainMinConfidence: { codec: int('conf', 60, 0, 100), routes: '*' },
	// Feature comparisons start from every runtime: few pass every feature test.
	featurePassRate: { codec: int('fpass', 0, 0, 100), routes: ['/features'] },
	cohortMode: { codec: str('cohort', 'shared', ['shared', 'per-engine'] as const), routes: '*' },
	average: { codec: str('avg', 'geo', ['geo', 'mean'] as const), routes: '*' },
	order: { codec: { param: 'order', def: [] as string[], parse: (s: string) => { const ids = [...new Set(s.split(',').filter(isCfg))]; return ids.length ? ids : undefined; }, ser: (v: string[]) => v.join(',') } as Codec<string[]>, routes: '*' },
	deltaFormat: { codec: str('delta', 'percent', ['factor', 'percent'] as const), routes: '*' },
	machine: { codec: { param: 'm', def: 'm1' as MachineId, parse: (s: string) => parseMachineParam(s), ser: (v: MachineId) => formatMachineParam(v) } as Codec<MachineId>, routes: '*' },
	snap: { codec: str('snap', 's1', ['s1', 's2']), routes: '*' },
	hide: { codec: hideCodec, routes: '*' },
	exec: { codec: str<Exec>('exec', 'compiler', ['all', 'compiler', 'interpreter']), routes: '*' },
	lang: { codec: str('lang', 'all'), routes: '*' },
	corpusScope: { codec: str<CorpusVisibility>('corpora', 'all', ['all', 'public', 'private'] as const), routes: '*' },
	wasmSpec: { codec: str<WasmSpec>('spec', 'all', ['all', '1.0', '2.0', '3.0']), routes: '*' },
	reqFeatures: {
		codec: {
			param: 'feat',
			def: [] as string[],
			parse: (s: string) => {
				const ids = [...new Set(s.split(',').map((x) => x.trim()).filter(Boolean))];
				return ids.length ? ids : undefined;
			},
			ser: (v: string[]) => v.join(',')
		} as Codec<string[]>,
		routes: '*'
	},
	group: { codec: str<OvKey>('view', 'lat', ['lat', 'calls', 'mem', 'cov', 'conf']), routes: ['/benchmarks'] },
	metric: { codec: str<MetricKey>('metric', 'steady', METRICS), routes: ['/benchmarks'] },
	tag: { codec: nullable('tag'), routes: ['/benchmarks'] },
	q: { codec: str('q', ''), routes: ['/benchmarks'] },
	sortBy: { codec: sortCodec, routes: ['/benchmarks'] },
	otMetric: { codec: str<OtMetricKey>('ot', 'exec', OT_KEYS), routes: ['/benchmarks', '/history'] },
	histMode: { codec: str('mode', 'rank', ['rank', 'ratio', 'change'] as const), routes: ['/history'] },
	histFrom: { codec: int('from', 0, 0, 10000), routes: ['/history', '/benchmarks', '/bench/[...id]'] },
	histTo: { codec: int('to', Math.max(0,SNAPS.length-1), 0, 10000), routes: ['/history', '/benchmarks', '/bench/[...id]'] },
	histCfg: { codec: str<CfgId>('cfg', defaultConfig, configIds()), routes: ['/history'] },
	compatView: { codec: str('view', 'support', ['support', 'tests', 'perf'] as const), routes: ['/features'] },
	perfMetric: { codec: str('pm', 'exec', ['exec', 'compile', 'mem'] as const), routes: ['/features'] },
	bdTab: {
		codec: str('tab', 'latency', ['latency', 'memory', 'history', 'run'] as const),
		routes: ['/bench/[...id]']
	},
	memSel: { codec: memSelCodec, routes: ['/bench/[...id]'] },
	memMetric: { codec: str('mm', 'rss', ['rss', 'pss', 'linear'] as const), routes: ['/bench/[...id]'] },
	memAligned: { codec: bool('aligned'), routes: ['/bench/[...id]'] },
	kernel: { codec: str('kernel', 'arithmetic/1'), routes: ['/[proposal=proposal]'] },
	xWork: { codec: str('work', ''), routes: ['/compare'] },
	xReuse: { codec: str('reuse', 'single', ['single', 'shared', 'cached'] as const), routes: ['/compare'] },
	xLog: { codec: num('n', 2, 0, 6), routes: ['/compare'] }
} satisfies Record<string, { codec: Codec<any>; routes: '*' | string[] }>;

type Fields = typeof FIELDS;

/**
 * Server rendering does not memoize $derived, and every visibility check reads these rows, so a
 * full workload scan per read made prerendering the workload matrix quadratic. Cache per dataset.
 */
let filterRowsCache: { view: unknown; key: string; rows: ReturnType<typeof runtimeFilterRows> } | undefined;
function cachedFilterRows(machine: MachineId, features: boolean, average: 'geo' | 'mean', corpusScope: CorpusVisibility) {
	const view = datasetView.current;
	const hideWago = hideWagoInUI();
	const configs = hideWago ? CFG.filter((c) => c.rt !== 'wago') : CFG;
	const key = `${datasetView.generation}|${machine}|${features}|${average}|${corpusScope}|${hideWago}|${configs.map((c) => c.id).join()}`;
	if (filterRowsCache?.view === view && filterRowsCache.key === key) return filterRowsCache.rows;
	const rows = runtimeFilterRows(view, machine, configs, features, average, corpusScope);
	filterRowsCache = { view, key, rows };
	return rows;
}
type FieldKey = keyof Fields;

class UiState {
	// scope
	deltaFormat = $state<'factor' | 'percent'>('percent');
	machine = $state<MachineId>('m1');
	snap = $state<'s1' | 's2'>('s1');
	hide = $state<Partial<Record<CfgId, boolean>>>({});
	/** Execution-model filter; combined with the per-runtime `hide` choices in `scope.hide`. */
	exec = $state<Exec>('compiler');
	/** Implementation-language filter ('all' or a langOf group); combined like `exec`. */
	lang = $state('all');
	/** Corpora visibility filter ('all' | 'public' | 'private'). */
	corpusScope = $state<CorpusVisibility>('all');
	/** Wasm specification compliance filter ('all' | '1.0' | '2.0' | '3.0'). */
	wasmSpec = $state<WasmSpec>('all');
	/** Individual Wasm features required (AND). */
	reqFeatures = $state<string[]>([]);
	/** How workload results combine into one number. */
	average = $state<'geo' | 'mean'>('geo');
	/** Reader-chosen engine order (empty = alphanumeric); lives in engineOrder so CFG can apply it. */
	get order() { return engineOrder.ids; }
	set order(ids: string[]) { engineOrder.ids = ids; }
	runtimeFilters = $state<RuntimeFilters>(emptyRuntimeFilters());
	/** Minimum main-corpus workload pass rate for a runtime to remain in the comparison. */
	mainPassRate = $state(100);
	/** Minimum holdout confidence score (0–100) for a runtime to remain in the comparison. */
	mainMinConfidence = $state(60);
	/** Minimum feature-test pass rate on feature comparisons. */
	featurePassRate = $state(0);
	/** The pass-rate floor of the current comparison. */
	get passRate() { return this.filterFeatures ? this.featurePassRate : this.mainPassRate; }
	set passRate(v: number) { if (this.filterFeatures) this.featurePassRate = v; else this.mainPassRate = v; }
	/** The confidence floor of the current comparison (inactive on /features). */
	get minConfidence() { return this.filterFeatures ? 0 : this.mainMinConfidence; }
	set minConfidence(v: number) { if (!this.filterFeatures) this.mainMinConfidence = v; }
	filterFeatures = $state(false);
	filterOpen = $state(false);
	/** Ephemeral cross-component hover highlight for a runtime config (e.g. ScopeBar ↔ Compare). */
	hoveredEngine = $state<CfgId | null>(null);
	filterRows = $derived(cachedFilterRows(this.machine,this.filterFeatures,this.average,this.corpusScope));
	baseHide: Partial<Record<CfgId,boolean>> = $derived({
		...this.hide,
		...Object.fromEntries(CFG.filter((c) => (this.exec !== 'all' && execOf(c) !== this.exec) || (this.lang !== 'all' && langOf(c) !== this.lang) || !featureSupport.matches(c, this.wasmSpec, this.reqFeatures)).map((c) => [c.id, true]))
	});
	filterMatches = $derived(filterRuntimes(
		this.filterRows.filter(c => !this.baseHide[c.id as CfgId] && !!viewData.hosts[this.machine].configurations[c.id as CfgId]),
		{
			...this.runtimeFilters,
			rules: [
				...this.runtimeFilters.rules,
				...(this.filterRows.some(c => c.values.pass != null) ? [{ metric: 'pass' as const, top: 100, limit: this.passRate }] : []),
				...(this.minConfidence > 0 && this.filterRows.some(c => c.values.conf != null) ? [{ metric: 'conf' as const, top: 100, limit: this.minConfidence }] : [])
			]
		}
	));
	runtimeFilterActive = $derived(!!this.runtimeFilters.name.trim() || this.runtimeFilters.rules.length > 0 || this.filterRows.some(c => c.values.pass != null) || (this.minConfidence > 0 && this.filterRows.some(c => c.values.conf != null)));
	shownHide: Partial<Record<CfgId,boolean>> = $derived(this.cachedShownHide());
	/**
	 * Every cell reads scope.hide, and server rendering recomputes $derived on each read, so the
	 * filter chain is cached on its inputs. All inputs are read before the cache check, so client
	 * dependency tracking is unchanged.
	 */
	#shownCache: { inputs: unknown[]; value: Partial<Record<CfgId, boolean>> } | undefined;
	private cachedShownHide(): Partial<Record<CfgId, boolean>> {
		const inputs: unknown[] = [this.filterRows, this.hide, this.runtimeFilters, this.exec, this.lang, this.wasmSpec, this.reqFeatures, featureSupport.loaded, this.passRate, this.minConfidence, this.machine, datasetView.generation, CFG.length];
		const hit = this.#shownCache;
		if (hit && hit.inputs.length === inputs.length && hit.inputs.every((v, i) => v === inputs[i])) return hit.value;
		const value = !this.runtimeFilterActive ? this.baseHide : { ...this.baseHide, ...Object.fromEntries(CFG.filter((c) => !this.filterMatches.has(c.id)).map((c) => [c.id, true])) };
		this.#shownCache = { inputs, value };
		return value;
	}
	baseline = $derived(comparisonBaseline(defaultConfig, CFG.filter(c => viewData.hosts[this.machine].configurations[c.id]).map(c => c.id)));
	// Every workload counts equally in averages; no per-corpus weighting.
	weighting = $state<'corpus' | 'workload'>('workload');
	cohortMode = $state<'shared' | 'per-engine'>('shared');
	adv = $state(false);
	theme = $state<'dark' | 'light'>('dark');
	drawer = $state<Drawer | null>(null);

	// benchmarks
	group = $state<OvKey>('lat');
	metric = $state<MetricKey>('steady');
	tag = $state<string | null>(null);
	q = $state('');
	sortBy = $state<{ id: CfgId; dir: 1 | -1 } | null>(null);
	collapsed = $state<Record<string, boolean>>({});
	expanded = $state<Record<string, boolean>>({});
	otMetric = $state<OtMetricKey>('exec');

	// history
	histMode = $state<'rank' | 'ratio' | 'change'>('rank');
	histFrom = $state(0);
	histTo = $state(SNAPS.length-1);
	histCfg = $state<CfgId>(defaultConfig);

	// features
	compatView = $state<'support' | 'tests' | 'perf'>('support');
	perfMetric = $state<'exec' | 'compile' | 'mem'>('exec');
	compatOpen = $state<Record<string, boolean>>({ simd: true, threads: true });

	// benchmark detail
	bdTab = $state<'latency' | 'memory' | 'history' | 'run'>('latency');
	memSel = $state<CfgId[]>(['A', 'C', 'F']);
	memMetric = $state<'rss' | 'pss' | 'linear'>('rss');
	memAligned = $state(false);

	// proposals
	kernel = $state('arithmetic/1');

	// compare
	xWork = $state('');
	xReuse = $state<'single' | 'shared' | 'cached'>('single');
	xLog = $state(2);

	scope: Scope = $derived({ machine: this.machine, baseline: this.baseline, weighting: this.weighting, cohortMode: this.cohortMode, average: this.average, hide: this.shownHide, snapshot:this.snap, exec: this.exec, corpusScope: this.corpusScope });

	/** Applies URL params for `routeId`. Scope keys missing from the URL keep their current value. */
	loadFromUrl(url: URL, routeId: string | null) {
		const sp = url.searchParams;
		for (const [key, f] of Object.entries(FIELDS) as [FieldKey, Fields[FieldKey]][]) {
			const global = f.routes === '*';
			if (!global && !(routeId && (f.routes as string[]).includes(routeId))) continue;
			const raw = sp.get(f.codec.param);
			const parsed = raw == null ? undefined : (f.codec.parse as (s: string) => unknown)(raw);
			if (parsed !== undefined) (this as any)[key] = parsed;
			else if (!global) (this as any)[key] = key === 'histTo' ? Math.max(0, (viewData.history[this.machine]?.points.length ?? 0) - 1) : structuredClone(f.codec.def);
			else if (raw != null) (this as any)[key] = structuredClone(f.codec.def);
		}
		// Known from the route, before the scope bar mounts, so filters apply at once.
		this.filterFeatures = routeId === '/features';
		if (['roundTrip','hostWasm','wasmHostLoop'].includes(sp.get('ot')||'')) this.otMetric = 'callTotal';
		if (this.histFrom >= this.histTo) this.histFrom = Math.max(0, this.histTo - 1);
	}

	/** Query string representing current state for `routeId`, omitting defaults. */
	toSearch(routeId: string | null): string {
		const sp = new URLSearchParams();
        if(datasetView.revision)sp.set('revision',datasetView.revision);
		const latestHistTo = Math.max(0, (viewData.history[this.machine]?.points.length ?? 0) - 1);
		for (const [key, f] of Object.entries(FIELDS) as [FieldKey, Fields[FieldKey]][]) {
			if (f.routes !== '*' && !(routeId && (f.routes as string[]).includes(routeId))) continue;
			const v = (this as any)[key];
			const s = (f.codec.ser as (v: unknown) => string)(v);
			const d = (f.codec.ser as (v: unknown) => string)(f.codec.def);
			if(key==='machine'){sp.set(f.codec.param,s);continue;}
			if(key==='histTo'){if(typeof v==='number'&&v<latestHistTo)sp.set(f.codec.param,s);continue;}
			if (s !== d && s !== '') sp.set(f.codec.param, s);
		}
		const out = sp.toString();
		return out ? '?' + out : '';
	}

	/** Open a runtime profile for one backend; without `c` the runtime's first backend on this machine. */
	openProfile(rt: string, c?: CfgId) {
		this.drawer = { type: 'profile', rt, c };
	}

	/** Open the workload summary sidebar for one workload id. */
	openWorkload(b: string) {
		this.drawer = { type: 'workload', b };
	}
}

export const ui = new UiState();
