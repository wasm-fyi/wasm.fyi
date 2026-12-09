// Shared runtime selection for the scope bar, its engine tray and the filter panel: why a runtime
// is in or out, and how to bring one back by lifting only the constraints that exclude it.
import { ui } from './state.svelte';
import { featureSupport } from './feature-support.svelte';
import { CFG, execOf, platformOf, type Exec } from './data/runtimes';
import type { CfgId } from './data/types';
import { emptyRuntimeFilters, nameMatcher } from './runtime-filters';

export type Why = { kind: 'shown' | 'manual' | 'exec' | 'lang' | 'spec' | 'feature' | 'pass' | 'name' | 'rank'; text: string };

export const passOf = (id: string) => ui.filterRows.find((r) => r.id === id)?.values.pass ?? null;

/** Why each runtime is in or out, naming the first constraint that removes it. */
export function exclusions(ids: readonly CfgId[]): Map<CfgId, Why> {
	const matches = nameMatcher(ui.runtimeFilters.name);
	const rows = new Map(ui.filterRows.map((r) => [r.id, r]));
	const out = new Map<CfgId, Why>();
	for (const id of ids) {
		const c = CFG.find((x) => x.id === id);
		if (!c) continue;
		const pass = rows.get(id)?.values.pass ?? null;
		let w: Why;
		if (ui.exec !== 'all' && execOf(c) !== ui.exec) w = { kind: 'exec', text: execOf(c) === 'interpreter' ? 'interpreter' : 'compiler' };
		else if (ui.lang !== 'all' && platformOf(c) !== ui.lang) w = { kind: 'lang', text: platformOf(c) };
		else if (ui.wasmSpec && ui.wasmSpec !== 'all' && !featureSupport.supportsSpec(c, ui.wasmSpec)) w = { kind: 'spec', text: `no Wasm ${ui.wasmSpec}` };
		else if (ui.reqFeatures?.length && featureSupport.missingFeatures(c, ui.reqFeatures).length) w = { kind: 'feature', text: `no ${featureSupport.missingFeatures(c, ui.reqFeatures).slice(0, 2).join(', ')}` };
		else if (ui.hide[id]) w = { kind: 'manual', text: 'hidden' };
		else if (!ui.scope.hide[id]) w = { kind: 'shown', text: '' };
		else if (pass != null && pass < ui.passRate) w = { kind: 'pass', text: `below ${ui.passRate}%` };
		else if (!matches(rows.get(id)?.name ?? c.rt)) w = { kind: 'name', text: 'name' };
		else w = { kind: 'rank', text: 'outside ranking' };
		out.set(id, w);
	}
	return out;
}

/** Show one runtime by lifting only the constraints that exclude it. */
export function includeRuntime(id: CfgId) {
	const c = CFG.find((x) => x.id === id);
	if (!c) return;
	const w = exclusions([id]).get(id);
	const nextHide: Partial<Record<CfgId, boolean>> = { ...ui.hide };
	if (ui.exec !== 'all' && execOf(c) !== ui.exec) {
		const prevExec = ui.exec;
		for (const x of CFG) {
			if (x.id !== id && execOf(x) !== prevExec) nextHide[x.id] = true;
		}
		ui.exec = 'all';
	}
	if (ui.lang !== 'all' && platformOf(c) !== ui.lang) ui.lang = 'all';
	if (ui.wasmSpec && ui.wasmSpec !== 'all' && !featureSupport.supportsSpec(c, ui.wasmSpec)) ui.wasmSpec = 'all';
	if (ui.reqFeatures?.length) {
		const missing = new Set(featureSupport.missingFeatures(c, ui.reqFeatures));
		if (missing.size) ui.reqFeatures = ui.reqFeatures.filter((f) => !missing.has(f));
	}
	const pass = passOf(id);
	if (pass != null && pass < ui.passRate) ui.passRate = Math.floor(pass);
	if (w?.kind === 'name' || w?.kind === 'rank') ui.runtimeFilters = emptyRuntimeFilters();
	nextHide[id] = false;
	ui.hide = nextHide;
}

/** Switch execution-model filter and reset manual per-runtime hides so the filter is exact. */
export function selectExec(exec: Exec) {
	ui.exec = exec;
	ui.hide = {};
}

export function toggleRuntime(id: CfgId) {
	if (!ui.scope.hide[id]) ui.hide = { ...ui.hide, [id]: true };
	else includeRuntime(id);
}

export function soloRuntime(id: CfgId) {
	includeRuntime(id);
	ui.hide = Object.fromEntries(CFG.map((x) => [x.id, x.id !== id]));
}

export function resetScope() {
	ui.runtimeFilters = emptyRuntimeFilters();
	ui.exec = 'all';
	ui.lang = 'all';
	ui.wasmSpec = 'all';
	ui.reqFeatures = [];
	ui.passRate = 0;
	ui.hide = {};
}
