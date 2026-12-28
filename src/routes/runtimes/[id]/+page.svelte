<script lang="ts">
	import GlorpRuntime from '$lib/components/GlorpRuntime.svelte';
	import PageHead from '$lib/components/PageHead.svelte';
	import Swatch from '$lib/components/Swatch.svelte';
	import FlagIcon from '$lib/components/FlagIcon.svelte';
	import PlugIcon from '$lib/components/PlugIcon.svelte';
	import { getAdapter, declaredFeature } from '$lib/data/adapters';
	import { FEATURE_ROWS } from '$lib/data/features';
	import { CFG, FEATURE_CFG, configVersion } from '$lib/data/runtimes';
	import { fmtU } from '$lib/format';
	import { heatPassRate } from '$lib/heat';
	import { siteHref } from '$lib/links';
	import { absOf, combinedLatency, correctnessWorkloadCount, cov, featureContracts, isVisible } from '$lib/model';
	import { ui } from '$lib/state.svelte';
	import { viewData } from '$lib/view-data';
	import { declaredSupportCell, runtimeFeatureTrack } from '$lib/support';
	import { tipCard } from '$lib/tip';

	let { data } = $props();

	const adapter = $derived(getAdapter(data.id)!);
	const profileScope = $derived({ ...ui.scope, hide: {}, cohortMode: 'per-engine' as const });
	const cfgs = $derived(
		CFG.filter((c) =>
			c.rt === data.id &&
			(data.id === 'wago' ? Boolean(viewData.hosts[profileScope.machine]?.configurations[c.id]) : isVisible(profileScope, c))
		)
	);
	const allCfgs = $derived(CFG.filter((c) => c.rt === data.id));
	const primary = $derived(cfgs[0] ?? allCfgs[0]);
	const peerCount = $derived(CFG.filter((c) => isVisible(profileScope, c)).length);
	const totalWorkloads = $derived(correctnessWorkloadCount(profileScope));

	const rankOf = (val: number | null, fn: (c: (typeof CFG)[number]) => number | null) => {
		if (val == null || !Number.isFinite(val)) return '';
		const vals = CFG.filter((c) => isVisible(profileScope, c))
			.map((c) => fn(c))
			.filter((v): v is number => v != null && Number.isFinite(v) && v > 0)
			.sort((a, b) => a - b);
		const idx = vals.findIndex((v) => v >= val - 1e-9);
		if (idx < 0) return '';
		const p = idx + 1;
		const ord = p === 1 ? '1st' : p === 2 ? '2nd' : p === 3 ? '3rd' : `${p}th`;
		return `${ord}/${vals.length}`;
	};

	const backendCards = $derived(
		cfgs.map((c) => {
			const s = profileScope;
			const compile = absOf(s, 'lat', c.id, 0)?.v ?? null;
			const inst = absOf(s, 'lat', c.id, 1)?.v ?? null;
			const first = absOf(s, 'lat', c.id, 2)?.v ?? null;
			const steady = absOf(s, 'lat', c.id, 3)?.v ?? null;
			const startup = combinedLatency(s, c, [0, 1])?.total ?? null;
			const e2e = combinedLatency(s, c, [0, 1, 2])?.total ?? null;
			const rss = absOf(s, 'mem', c.id, 2)?.v ?? absOf(s, 'mem', c.id, 3)?.v ?? null;
			const cv = cov(c.id, s);
			const ver = configVersion(s.machine, c.id);
			return {
				c,
				ver,
				passed: cv[0],
				metrics: [
					{ k: 'Module load', v: compile != null ? fmtU(compile, 'ms') : '—', r: rankOf(compile, (x) => absOf(s, 'lat', x.id, 0)?.v ?? null) },
					{ k: 'Instantiate', v: inst != null ? fmtU(inst, 'ms') : '—', r: rankOf(inst, (x) => absOf(s, 'lat', x.id, 1)?.v ?? null) },
					{ k: 'Startup', v: startup != null ? fmtU(startup, 'ms') : '—', r: rankOf(startup, (x) => combinedLatency(s, x, [0, 1])?.total ?? null) },
					{ k: 'First call', v: first != null ? fmtU(first, 'ms') : '—', r: rankOf(first, (x) => absOf(s, 'lat', x.id, 2)?.v ?? null) },
					{ k: 'Steady', v: steady != null ? fmtU(steady, 'ms') : '—', r: rankOf(steady, (x) => absOf(s, 'lat', x.id, 3)?.v ?? null) },
					{ k: 'Cold start', v: e2e != null ? fmtU(e2e, 'ms') : '—', r: rankOf(e2e, (x) => combinedLatency(s, x, [0, 1, 2])?.total ?? null) },
					{ k: 'Peak RSS', v: rss != null ? fmtU(rss, 'MiB') : '—', r: rankOf(rss, (x) => absOf(s, 'mem', x.id, 2)?.v ?? absOf(s, 'mem', x.id, 3)?.v ?? null) }
				]
			};
		})
	);

	const featureGroups = $derived.by(() => {
		const primaryFeatCfg = FEATURE_CFG.find((x) => x.rt === data.id);
		return [...new Set(FEATURE_ROWS.map((f) => f.g))].map((g) => ({
			g,
			rows: FEATURE_ROWS.filter((f) => f.g === g).map((f) => {
				const contracts = featureContracts(f.id).length;
				const decl = declaredFeature(data.id, f.id);
				const dMeta = decl ? declaredSupportCell(decl) : null;
				if (contracts && primaryFeatCfg) {
					const rel = runtimeFeatureTrack(data.id, f, ui.scope, 'stable', undefined, primaryFeatCfg.id);
					const dev = runtimeFeatureTrack(data.id, f, ui.scope, 'development', undefined, primaryFeatCfg.id);
					const track = rel.configurations.length ? rel : dev.configurations.length ? dev : null;
					if (track) {
						const all = track.expected > 0 && track.pass === track.expected;
						const partial = track.pass > 0 && track.pass < track.expected;
						const bg = heatPassRate(track.pass, track.expected);
						const isFlag = track.pass === 0 && decl?.status === 'flag';
						const isPlugin = decl?.status === 'plugin';
						return {
							f,
							sym: all ? '✓' : partial ? '~' : isFlag || isPlugin ? '' : '✕',
							isFlag,
							isPlugin,
							bg,
							detail: `${track.pass}/${track.expected}${decl?.flag ? ` · ${decl.flag}` : decl?.plugin ? ` · ${decl.plugin}` : ''}`,
							tip: tipCard({ title: f.name, value: `${track.pass}/${track.expected} passed`, heat: bg, sub: decl?.flag || decl?.plugin || '' })
						};
					}
				}
				const shortDecl =
					decl?.flag ||
					decl?.plugin ||
					(decl?.status === 'default'
						? 'Declared'
						: decl?.status === 'not-applicable'
							? 'n/a'
							: decl?.status === 'not-planned'
								? 'Not planned'
								: decl?.status === 'in-progress'
									? 'In progress'
									: decl?.status === 'partial'
										? 'Partial'
										: decl?.status === 'unsupported'
											? 'Unsupported'
											: '—');
				return {
					f,
					sym: dMeta && decl?.status !== 'flag' && decl?.status !== 'plugin' ? dMeta.glyph : decl ? '' : '–',
					isFlag: decl?.status === 'flag',
					isPlugin: decl?.status === 'plugin',
					bg: dMeta?.bg ?? 'transparent',
					detail: shortDecl,
					tip: tipCard({ title: f.name, value: dMeta?.label ?? 'Not tested', sub: decl ? 'declared' : '', note: decl?.note || '' })
				};
			})
		}));
	});
</script>

<svelte:head>
	<title>{adapter.name} · Runtimes · wasm.fyi</title>
</svelte:head>

<div class="crumb small fg3">
	<a href={siteHref('/runtimes')}>← All runtimes</a>
</div>

<div class="top">
	<PageHead title={adapter.name}>
		{#snippet sub()}
			{[adapter.language, adapter.ecosystem, adapter.license].filter(Boolean).join(' · ')}
		{/snippet}
	</PageHead>
	<div class="acts">
		{#if primary}
			<a class="btn solid" href={siteHref(`/compare?a=${encodeURIComponent(primary.id)}`)}>Compare {adapter.name} →</a>
		{/if}
		{#if adapter.repository}
			<a class="btn" href={adapter.repository} target="_blank" rel="noopener">Repository ↗</a>
		{/if}
		{#if adapter.website}
			<a class="btn" href={adapter.website} target="_blank" rel="noopener">Website ↗</a>
		{/if}
	</div>
</div>

{#if backendCards.length}
	<section class="sec">
		<h2>Measured performance</h2>
		<div class="bgrid">
			{#each backendCards as b (b.c.id)}
				<div class="bcard">
					<div class="bhead">
						<span class="bname"><Swatch marker={b.c} size={9} /><strong>{b.c.be}</strong><span class="mono micro fg3">{b.ver}</span></span>
						<span class="mono small fg2">{b.passed}/{totalWorkloads} correct</span>
					</div>
					<dl class="mgrid mono">
						{#each b.metrics as m (m.k)}
							<div>
								<dt>{m.k}</dt>
								<dd>{m.v}{#if m.r}<span class="micro fg3"> {m.r}</span>{/if}</dd>
							</div>
						{/each}
					</dl>
				</div>
			{/each}
		</div>
	</section>
{:else}
	<div class="note">
		No benchmark snapshot for {adapter.name} on the selected host ({peerCount} other configurations measured). Switch hosts in the top bar or see declared feature support below.
	</div>
{/if}

<section class="sec">
	<h2 id="glorp">Glorp correctness</h2>
	<GlorpRuntime runtime={data.id} />
</section>

<section class="sec">
	<h2>Feature conformance &amp; declared support</h2>
	<div class="fgroups">
		{#each featureGroups as grp (grp.g)}
			<div class="fgrp">
				<h3>{grp.g}</h3>
				<div class="fgrid">
					{#each grp.rows as r (r.f.id)}
						<div class="frow" data-tip-card={r.tip}>
							<span class="fsym" style:background={r.bg}>
								{#if r.isPlugin}<PlugIcon size={12} />{:else if r.isFlag}<FlagIcon size={12} />{:else}<span class:na={r.sym === 'n/a'}>{r.sym}</span>{/if}
							</span>
							{#if r.f.page}
								<a class="fname" href={siteHref(`/${r.f.page}`)}>{r.f.name}</a>
							{:else}
								<span class="fname">{r.f.name}</span>
							{/if}
							<span class="fdet mono micro fg3">{r.detail}</span>
						</div>
					{/each}
				</div>
			</div>
		{/each}
	</div>
</section>

{#if adapter.bindings?.length}
	<section class="sec">
		<h2>Language bindings</h2>
		<div class="bind-row">
			{#each adapter.bindings as b (b.name)}
				{#if b.url}
					<a class="bind-pill mono" href={b.url} target="_blank" rel="noopener">
						<span class="fg">{b.ecosystem}</span>
						<span class="fg2">{b.name}</span>
						{#if b.mechanism}<span class="fg3">({b.mechanism})</span>{/if}
						<span class="fg3">↗</span>
					</a>
				{:else}
					<span class="bind-pill mono">
						<span class="fg">{b.ecosystem}</span>
						<span class="fg2">{b.name}</span>
						{#if b.mechanism}<span class="fg3">({b.mechanism})</span>{/if}
					</span>
				{/if}
			{/each}
		</div>
	</section>
{/if}

{#if adapter.notes?.length || (adapter.backends ?? []).some((b) => b.description)}
	<section class="sec">
		<h2>Adapter &amp; configuration notes</h2>
		<ul class="notes small fg2">
			{#each adapter.backends ?? [] as b (b.id)}
				{#if b.description}<li><strong class="fg">{b.name || b.id}{#if b.toolchain} <span class="mono micro fg3">({b.toolchain})</span>{/if}:</strong> {b.description}</li>{/if}
			{/each}
			{#each adapter.notes ?? [] as n (n)}
				<li>{n}</li>
			{/each}
		</ul>
	</section>
{/if}

<style>
	.crumb a {
		color: var(--fg3);
		text-decoration: none;
	}
	.crumb a:hover {
		color: var(--fg);
		text-decoration: underline;
	}
	.top {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 10px 16px;
	}
	.acts {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
	}
	.btn {
		display: inline-flex;
		align-items: center;
		padding: 4px 10px;
		font-size: 12px;
		border: 1px solid var(--line2);
		color: var(--fg);
		text-decoration: none;
		background: var(--bg2);
	}
	.btn:hover {
		border-color: var(--fg3);
	}
	.btn.solid {
		background: var(--fg);
		color: var(--bg);
		border-color: var(--fg);
		font-weight: 500;
	}
	.sec {
		display: flex;
		flex-direction: column;
		gap: 10px;
		border-top: 1px solid var(--line);
		padding-top: 16px;
	}
	h2 {
		font-size: 14px;
		font-weight: 600;
	}
	h3 {
		font-size: 12px;
		font-weight: 600;
		color: var(--fg2);
		margin: 0 0 6px;
	}
	.bgrid {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(320px, 1fr));
		gap: 10px;
	}
	.bcard {
		border: 1px solid var(--line);
		background: var(--bg2);
		padding: 12px 14px;
		display: flex;
		flex-direction: column;
		gap: 10px;
	}
	.bhead {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 8px;
	}
	.bname {
		display: flex;
		align-items: center;
		gap: 7px;
		font-size: 13px;
	}
	.mgrid {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(110px, 1fr));
		gap: 8px 12px;
		margin: 0;
	}
	.mgrid div {
		display: flex;
		flex-direction: column;
		gap: 1px;
	}
	.mgrid dt {
		font-family: var(--sans);
		font-size: 10px;
		color: var(--fg3);
	}
	.mgrid dd {
		margin: 0;
		font-size: 12.5px;
		color: var(--fg);
		display: flex;
		align-items: baseline;
		gap: 6px;
	}
	.fgroups {
		display: flex;
		flex-direction: column;
		gap: 14px;
	}
	.fgrid {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
		gap: 4px 10px;
	}
	.frow {
		display: grid;
		grid-template-columns: 28px minmax(0, 1fr) auto;
		align-items: center;
		gap: 8px;
		padding: 4px 8px 4px 0;
		border: 1px solid var(--line);
		background: var(--bg2);
	}
	.fsym {
		display: flex;
		align-items: center;
		justify-content: center;
		height: 100%;
		min-height: 26px;
		font-size: 13px;
		font-weight: 600;
		color: var(--fg);
	}
	.fsym .na {
		font-size: 10px;
		font-family: var(--mono);
		font-weight: 500;
		color: var(--fg3);
	}
	.fname {
		font-size: 12px;
		color: var(--fg);
		text-decoration: none;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	a.fname:hover {
		text-decoration: underline;
	}
	.fdet {
		max-width: 110px;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.bind-row {
		display: flex;
		flex-wrap: wrap;
		gap: 6px;
	}
	.bind-pill {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		padding: 4px 10px;
		font-size: 11.5px;
		border: 1px solid var(--line);
		background: var(--bg2);
		text-decoration: none;
	}
	a.bind-pill:hover {
		border-color: var(--fg3);
	}
	.notes {
		margin: 0;
		padding-left: 18px;
		display: flex;
		flex-direction: column;
		gap: 4px;
	}
	.fg {
		color: var(--fg);
	}
</style>
