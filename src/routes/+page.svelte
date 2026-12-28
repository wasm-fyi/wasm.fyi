<script lang="ts">
	import Brand from '$lib/components/Brand.svelte';
	import Swatch from '$lib/components/Swatch.svelte';
	import { hideWagoInUI } from '$lib/data/adapters';
	import { UNIT } from '$lib/data/snapshot';
	import { fmtU, n0 } from '$lib/format';
	import { href, siteHref } from '$lib/links';
	import { ui } from '$lib/state.svelte';
	import { HOME_METRICS as METRICS, type HomeMetric as MetricId } from '$lib/homepage';
	const IDS = Object.keys(METRICS) as MetricId[];
	const TOP = 10;
	let sortBy = $state<MetricId>('steady');
	function tabKey(e: KeyboardEvent) {
		const i = IDS.indexOf(sortBy);
		const next = e.key === 'ArrowRight' ? (i + 1) % IDS.length : e.key === 'ArrowLeft' ? (i - 1 + IDS.length) % IDS.length : e.key === 'Home' ? 0 : e.key === 'End' ? IDS.length - 1 : -1;
		if (next < 0) return;
		e.preventDefault();
		sortBy = IDS[next];
		(e.currentTarget as HTMLElement).querySelectorAll<HTMLButtonElement>('[role=tab]')[next]?.focus();
	}
	let { data } = $props();
	const machine = $derived(data.home?.machines[ui.machine]);
	const rawRanked = $derived(machine?.metrics[sortBy].rows ?? []);
	const ranked = $derived(hideWagoInUI() ? rawRanked.filter((r) => r.c.rt !== 'wago') : rawRanked);
	const hiddenWagoCount = $derived(hideWagoInUI() ? rawRanked.length - ranked.length : 0);
	const rankedCount = $derived(Math.max(0, (machine?.metrics[sortBy].total ?? 0) - hiddenWagoCount));
	const benchHref = $derived(siteHref(sortBy === 'calls' ? href('/benchmarks', { view: 'calls' }) : href('/benchmarks', { metric: sortBy === 'e2e' ? 'steady' : sortBy })));
	// Times and memory span orders of magnitude, so bars grow with log2(value / best):
	// the best gets the shortest bar and each doubling adds the same length.
	const logBar = (values: number[]) => {
		const lo = values.length ? Math.max(Math.min(...values), 1e-6) : 1;
		const span = 1 + Math.log2(Math.max(...values, lo) / lo);
		return (v: number) => ((1 + Math.log2(Math.max(v, lo) / lo)) / span) * 100;
	};
	const barOf = $derived(logBar(ranked.slice(0, TOP).map((r) => r.v)));
	const fmt = (v: number) => fmtU(v, UNIT[METRICS[sortBy].group]);
	const updated = $derived(machine?.updated);
	const host = $derived(machine?.host ?? '');
	const samples = $derived(data.home?.samples ?? {all:0,latest:0});
	const feat = $derived(machine?.features);
	const featTop = $derived(hideWagoInUI() ? (feat?.support.top ?? []).filter(({ who }) => who.rt !== 'wago') : (feat?.support.top ?? []));
</script>

<svelte:head>
	<title>wasm.fyi — The reference for WebAssembly runtimes</title>
</svelte:head>

<div class="home">
	<header class="hero">
		<div class="mark">
			<h1><Brand width={440} /></h1>
		</div>
		{#if samples.all}
			<div class="captures">
				<span class="big mono">{n0(samples.all)}</span>
				<span class="cap">timing samples captured</span>
				{#if samples.latest}<span class="cap sub mono">{n0(samples.latest)} in the current results</span>{/if}
			</div>
		{/if}
	</header>

	<div class="pitch">
		<p>Measuring WebAssembly runtimes on real programs: compile, startup, execution and memory</p>
		<div class="ctas">
			<a class="btn solid" href={siteHref('/benchmarks')}>Explore benchmarks <span aria-hidden="true">→</span></a>
			<a class="btn" href={siteHref('/features')}>Feature support</a>
		</div>
	</div>

	<section aria-labelledby="lb-title">
		<div class="lb-head">
			<h2 id="lb-title">Leaderboard</h2>
			<span class="meta">{[host, `${machine?.workloads ?? 0} workloads`, updated && `updated ${updated}`].filter(Boolean).join(' · ')}</span>
		</div>

		<!-- Roving tabindex: arrow keys, Home and End move between metrics. -->
		<div class="seg" role="tablist" aria-label="Rank by" tabindex="-1" onkeydown={tabKey}>
			{#each IDS as id (id)}
				<button role="tab" aria-selected={sortBy === id} tabindex={sortBy === id ? 0 : -1} aria-controls="lb-list" class:on={sortBy === id} onclick={() => (sortBy = id)}>{METRICS[id].label}</button>
			{/each}
		</div>

		<div class="box" id="lb-list" role="tabpanel" aria-label="{METRICS[sortBy].label} leaderboard">
			<ol class="lb">
				{#each ranked.slice(0, TOP) as r, i (r.c.id)}
					<li>
						<a href={benchHref}>
							<span class="rank mono">{i + 1}</span>
							<span class="name">
								<Swatch marker={r.c} size={10} />
								<span class="rt">{r.c.rt}</span>
								<span class="be">{r.c.be}</span>
							</span>
							<span class="track"><span class="bar" style:width="{barOf(r.v)}%" style:background={r.c.col}></span></span>
							<span class="val mono">{fmt(r.v)}</span>
						</a>
					</li>
				{:else}
					<li class="empty">Loading…</li>
				{/each}
			</ol>
			<a class="all" href={benchHref}>
				<span>{rankedCount > TOP ? `See all ${rankedCount} runtimes` : 'See every workload'} on Benchmarks</span>
				<span aria-hidden="true">→</span>
			</a>
		</div>
	</section>

	<section aria-labelledby="prop-title">
		<div class="lb-head">
			<h2 id="prop-title">Features &amp; Proposals</h2>
			{#if feat}<span class="meta">{feat.support.families} feature families · fast spec conformance tests</span>{/if}
		</div>
		<div class="box">
			<ol class="lb">
				{#each featTop as { who: c, full } (c.id)}
					<li>
						<a href={siteHref('/features')}>
							<span class="rank mono">{featTop.findIndex((x) => x.full === full) + 1}</span>
							<span class="name"><Swatch marker={c} size={10} /><span class="rt">{c.rt}</span><span class="be">{c.be}</span></span>
							<span class="track"><span class="bar" style:width="{(full / feat!.support.families) * 100}%" style:background={c.col}></span></span>
							<span class="val mono">{full} / {feat!.support.families}</span>
						</a>
					</li>
				{:else}
					<li class="empty">{data.home ? 'Not collected on this machine' : 'Loading…'}</li>
				{/each}
			</ol>
			<a class="all" href={siteHref('/features')}><span>Full feature support matrix</span><span aria-hidden="true">→</span></a>
		</div>
	</section>
</div>

<style>
	.home {
		width: 100%;
		max-width: 1040px;
		margin: 0 auto;
		display: flex;
		flex-direction: column;
		padding: 56px 0 24px;
	}

	/* Hero */
	.hero {
		display: flex;
		justify-content: space-between;
		align-items: flex-end;
		gap: 24px 48px;
		flex-wrap: wrap;
		padding-bottom: 40px;
		border-bottom: 1px solid var(--line);
	}
	h1 {
		margin: 0;
		line-height: 0;
	}
	.captures {
		display: flex;
		flex-direction: column;
		align-items: flex-end;
		gap: 2px;
		text-align: right;
	}
	.big {
		font-size: 34px;
		font-weight: 500;
		letter-spacing: -0.03em;
		line-height: 1.1;
		font-variant-numeric: tabular-nums;
	}
	.cap {
		font-size: 13px;
		color: var(--fg2);
	}
	.cap.sub {
		margin-top: 6px;
		font-size: 11px;
		color: var(--fg3);
	}
	.pitch {
		display: flex;
		justify-content: space-between;
		align-items: center;
		flex-wrap: wrap;
		gap: 20px 40px;
		padding: 32px 0 0;
	}
	.pitch p {
		margin: 0;
		max-width: 30ch;
		font-size: 20px;
		line-height: 1.4;
		color: var(--fg2);
		text-wrap: balance;
	}
	.ctas {
		display: flex;
		gap: 8px;
		flex-wrap: wrap;
	}
	.btn {
		display: inline-flex;
		align-items: center;
		gap: 8px;
		padding: 11px 18px;
		border: 1px solid var(--line2);
		font-size: 14px;
		font-weight: 500;
		text-decoration: none;
		transition: background 0.15s;
	}
	.btn:hover {
		background: var(--hover);
	}
	.btn.solid {
		background: var(--fg);
		border-color: var(--fg);
		color: var(--bg);
	}
	.btn.solid:hover {
		opacity: 0.88;
	}

	/* Sections */
	section {
		display: flex;
		flex-direction: column;
		gap: 16px;
		padding-top: 88px;
	}
	h2 {
		margin: 0 0 8px;
		font-size: 30px;
		font-weight: 600;
		letter-spacing: -0.02em;
	}
	.lb-head {
		display: flex;
		justify-content: space-between;
		align-items: baseline;
		flex-wrap: wrap;
		gap: 4px 16px;
	}
	.lb-head h2 {
		margin: 0;
	}
	.seg {
		display: inline-flex;
		align-self: flex-start;
		max-width: 100%;
		overflow-x: auto;
		scrollbar-width: none;
		border: 1px solid var(--line2);
	}
	.seg button {
		padding: 6px 12px;
		font-size: 13px;
		color: var(--fg2);
		white-space: nowrap;
	}
	.seg button + button {
		border-left: 1px solid var(--line);
	}
	.seg button:hover {
		color: var(--fg);
	}
	.seg button.on {
		background: var(--fg);
		color: var(--bg);
	}
	.meta {
		font-size: 13px;
		color: var(--fg3);
		text-decoration: none;
	}
	.box {
		border: 1px solid var(--line);
		background: var(--bg2);
	}
	/* Leaderboard */
	.lb {
		list-style: none;
		margin: 0;
		padding: 0;
	}
	.lb a {
		display: grid;
		grid-template-columns: 20px minmax(0, 15rem) 1fr 6rem;
		gap: 16px;
		align-items: center;
		padding: 11px 18px;
		border-bottom: 1px solid var(--line);
		font-size: 13px;
		text-decoration: none;
	}
	.lb a:hover {
		background: var(--hover);
	}
	.rank {
		font-size: 11px;
		color: var(--fg3);
	}
	.name {
		display: flex;
		align-items: center;
		gap: 10px;
		min-width: 0;
		white-space: nowrap;
	}
	.rt {
		font-weight: 500;
	}
	.be {
		overflow: hidden;
		text-overflow: ellipsis;
		color: var(--fg3);
	}
	.track {
		position: relative;
		display: block;
		height: 10px;
		background: var(--bg3);
	}
	.bar {
		position: absolute;
		inset: 0 auto 0 0;
	}
	.val {
		font-size: 12px;
		font-weight: 600;
		text-align: right;
		white-space: nowrap;
	}
	.empty {
		padding: 40px 18px;
		color: var(--fg3);
		text-align: center;
	}
	.all {
		display: flex;
		justify-content: space-between;
		padding: 14px 18px;
		font-size: 13px;
		font-weight: 500;
		text-decoration: none;
		transition: background 0.15s;
	}
	.all:hover {
		background: var(--hover);
	}

	@media (max-width: 760px) {
		.home {
			padding-top: 32px;
		}
		.hero :global(.logo) {
			width: 100% !important;
		}
		.mark {
			flex: 1 1 100%;
		}
		.captures {
			align-items: flex-start;
			text-align: left;
		}
		.big {
			font-size: 28px;
		}
		.pitch p {
			font-size: 17px;
		}
		section {
			padding-top: 64px;
		}
		h2 {
			font-size: 24px;
		}
	}
	@media (max-width: 520px) {
		.lb a {
			grid-template-columns: 14px minmax(0, 1fr) auto;
			gap: 10px;
			padding: 11px 14px;
		}
		/* The bar moves under the name as a thin rule instead of a column. */
		.lb a {
			row-gap: 6px;
		}
		.lb .track {
			grid-column: 2 / -1;
			grid-row: 2;
			height: 3px;
		}
		.seg {
			display: flex;
		}
		.seg button {
			flex: 1 0 auto;
			padding: 6px 8px;
			font-size: 12px;
		}
		.all {
			padding: 14px;
		}
	}
</style>
