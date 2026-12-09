import { beforeEach, describe, expect, it, vi } from 'vitest';

const state = vi.hoisted(() => ({
	exec: 'compiler' as 'all' | 'compiler' | 'interpreter',
	lang: 'all',
	passRate: 0,
	hide: {} as Record<string, boolean>,
	runtimeFilters: { name: '', rules: [] as unknown[] },
	filterRows: [] as { id: string; name: string; values: { pass: number | null } }[],
	get scope() {
		const hide: Record<string, boolean> = { ...this.hide };
		for (const c of cfgs) {
			if (this.exec !== 'all' && (c.interp ? 'interpreter' : 'compiler') !== this.exec) hide[c.id] = true;
		}
		return { hide };
	}
}));

const cfgs = vi.hoisted(() => [
	{ id: 'A', rt: 'wasmtime', be: 'cranelift', interp: false },
	{ id: 'G', rt: 'wago', be: 'go', interp: false },
	{ id: 'I', rt: 'wasm3', be: 'interpreter', interp: true },
	{ id: 'J', rt: 'wasmi', be: 'interpreter', interp: true }
]);

vi.mock('./state.svelte', () => ({ ui: state }));
vi.mock('./data/runtimes', () => ({
	CFG: cfgs,
	execOf: (c: { interp?: boolean }) => (c.interp ? 'interpreter' : 'compiler'),
	langOf: () => 'Rust',
	platformOf: () => 'Systems'
}));

import { selectExec, toggleRuntime } from './runtime-scope';

describe('runtime-scope exec filter and toggle', () => {
	beforeEach(() => {
		state.exec = 'compiler';
		state.lang = 'all';
		state.passRate = 0;
		state.hide = {};
		state.runtimeFilters = { name: '', rules: [] };
	});

	it('toggling an interpreter while on Compilers switches to All and enables only that interpreter', () => {
		// Hide one compiler manually first to ensure manual hides are preserved.
		state.hide = { A: true };
		toggleRuntime('I' as never);

		expect(state.exec).toBe('all');
		expect(state.hide['I']).toBe(false);
		expect(state.hide['J']).toBe(true);
		expect(state.hide['A']).toBe(true);
		expect(state.hide['G']).toBeUndefined();
	});

	it('clicking Compilers / Interpreters / All resets manual hides to that exact filter', () => {
		state.exec = 'all';
		state.hide = { A: true, J: true, I: false };

		selectExec('compiler');
		expect(state.exec).toBe('compiler');
		expect(state.hide).toEqual({});
		expect(state.scope.hide['A']).toBeUndefined();
		expect(state.scope.hide['G']).toBeUndefined();
		expect(state.scope.hide['I']).toBe(true);
		expect(state.scope.hide['J']).toBe(true);

		state.hide = { G: true };
		selectExec('interpreter');
		expect(state.exec).toBe('interpreter');
		expect(state.hide).toEqual({});

		state.hide = { I: true };
		selectExec('all');
		expect(state.exec).toBe('all');
		expect(state.hide).toEqual({});
	});
});
