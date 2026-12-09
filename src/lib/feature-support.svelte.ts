import type { Cfg } from './data/types';

export type WasmSpec = 'all' | '1.0' | '2.0' | '3.0';

export type CatalogFeature = {
	id: string;
	name: string;
	spec: string | null;
	phase: number | string;
	url: string;
};

export type CatalogGroup = {
	id: string;
	name: string;
	features: CatalogFeature[];
};

type EngineFeatures = Record<string, { status: string; flag?: string }>;

class FeatureSupportStore {
	groups = $state<CatalogGroup[]>([]);
	engines = $state<Record<string, EngineFeatures>>({});
	loaded = $state(false);
	#loading = false;

	ensureLoaded() {
		if (this.loaded || this.#loading || typeof fetch === 'undefined') return;
		this.#loading = true;
		void fetch('/api/v1/features.json')
			.then((r) => (r.ok ? r.json() : null))
			.then((d) => {
				if (!d) return;
				this.groups = d.catalog?.groups ?? [];
				const map: Record<string, EngineFeatures> = {};
				for (const eng of d.engines ?? []) {
					if (eng?.id && eng.features) map[eng.id] = eng.features;
				}
				this.engines = map;
				this.loaded = true;
			})
			.catch(() => {})
			.finally(() => {
				this.#loading = false;
			});
	}

	featuresOf(c: Cfg): EngineFeatures | null {
		if (!this.loaded) return null;
		const rtLower = c.rt.toLowerCase().replace(/\s+/g, '');
		const key = rtLower === 'javascriptcore' ? 'jsc' : rtLower;
		return this.engines[key] ?? this.engines[key.split('-')[0]] ?? null;
	}

	specFeatureIds(spec: WasmSpec): string[] {
		if (spec === 'all') return [];
		const wanted = spec === '1.0' ? new Set(['1.0']) : spec === '2.0' ? new Set(['1.0', '2.0']) : new Set(['1.0', '2.0', '3.0']);
		const ids: string[] = [];
		for (const g of this.groups) {
			for (const f of g.features) {
				if (f.spec && wanted.has(f.spec)) ids.push(f.id);
			}
		}
		return ids;
	}

	supportsFeature(c: Cfg, featureId: string, treatNaAsSupported = false): boolean {
		if (!this.loaded) return true;
		const feats = this.featuresOf(c);
		if (!feats) return false;
		const st = feats[featureId]?.status;
		return st === 'default' || st === 'flag' || (treatNaAsSupported && st === 'na');
	}

	supportsSpec(c: Cfg, spec: WasmSpec): boolean {
		if (spec === 'all' || !this.loaded) return true;
		const req = this.specFeatureIds(spec);
		if (!req.length) return true;
		// Non-JS standalone runtimes mark JS-host-only builtins (js-string-builtins) as "na".
		return req.every((id) => this.supportsFeature(c, id, true));
	}

	matches(c: Cfg, spec: WasmSpec, reqFeatures: readonly string[]): boolean {
		if (spec === 'all' && !reqFeatures.length) return true;
		if (!this.loaded) return true;
		if (!this.supportsSpec(c, spec)) return false;
		return reqFeatures.every((id) => this.supportsFeature(c, id, false));
	}

	missingFeatures(c: Cfg, reqFeatures: readonly string[]): string[] {
		if (!this.loaded) return [];
		return reqFeatures.filter((id) => !this.supportsFeature(c, id, false));
	}
}

export const featureSupport = new FeatureSupportStore();
