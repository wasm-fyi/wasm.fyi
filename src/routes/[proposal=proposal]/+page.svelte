<script lang="ts">
	import { siteHref } from '$lib/links';
	import PageHead from '$lib/components/PageHead.svelte';
	import MatrixTable from '$lib/components/MatrixTable.svelte';
	import FeatureCorpora from '$lib/components/FeatureCorpora.svelte';
	import { BROWSERS, FEATS, PROPS } from '$lib/data/features';
	import { FEATURE_CFG, RTS } from '$lib/data/runtimes';
	import { declaredFeature, hideWagoInUI } from '$lib/data/adapters';
	import { featureContracts } from '$lib/model';
	import type { SupportCode } from '$lib/data/types';
	import { PROPOSAL_IDS } from '$lib/links';
	import { ui } from '$lib/state.svelte';
	import { browserCell, declaredSupportCell, engineFeatureVersions, supportCell, supportOf } from '$lib/support';
	import { apiView } from '$lib/api/controller.svelte';

	let { data } = $props();

	const P = $derived(PROPS[data.id]);
	const PF = $derived(FEATS.find((f) => f.id === data.id)!);
	const status = $derived([
		{ k: 'Phase', v: PF.phase },
		{ k: 'Standard', v: P.ver },
		{ k: 'Spec repository', v: P.repo },
		{ k: 'Evidence scope', v: 'Fast spec conformance tests + engine feature manifests (testing only)' }
	]);
	const browsers = $derived(BROWSERS.map((b, i) => ({ name: b, ...browserCell(PF.b[i]) })));
	const tools = $derived(P.tools.map(([name, c, flag]) => ({ name, flag, ...supportCell(c) })));
	const tests = $derived(featureContracts(data.id));
	const channels = ['stable', 'development'] as const;
	const engines = $derived(
		FEATURE_CFG.filter((c) => {
			if ((c.rt === 'wago' && hideWagoInUI()) || ui.scope.hide[c.id]) return false;
			const hasMeasured = channels.some((ch) => engineFeatureVersions(c.rt, ui.scope, ch, c.id).length > 0);
			const isPrimary = FEATURE_CFG.find((x) => x.rt === c.rt)?.id === c.id;
			return hasMeasured || (isPrimary && Boolean(declaredFeature(c.rt, data.id)));
		})
	);
	const visibleRts = $derived(RTS.filter((r) => !(r.id === 'wago' && hideWagoInUI())));
	const readiness = $derived.by(() => {
		const counts = { y: 0, f: 0, p: 0, n: 0, total: visibleRts.length };
		for (const r of visibleRts) {
			const c = supportOf(r.id, PF, ui.scope);
			if (c === 'y') counts.y++;
			else if (c === 'f') counts.f++;
			else if (c === 'p') counts.p++;
			else if (c === 'n') counts.n++;
		}
		return counts;
	});
	const groups = $derived(
		(
			[
				['y', 'Supported'],
				['f', 'Flag / plugin'],
				['p', 'Partial / in progress'],
				['n', 'Unsupported'],
				['-', 'Not planned'],
				['?', 'Unknown']
			] as [SupportCode, string][]
		)
			.map(([code, label]) => ({
				label,
				glyph: supportCell(code).glyph,
				items: visibleRts.filter((r) => supportOf(r.id, PF, ui.scope) === code).map((r) => {
					const decl = declaredFeature(r.id, PF.id);
					return { r, decl, meta: decl ? declaredSupportCell(decl) : null };
				})
			}))
			.filter((x) => x.items.length)
	);
</script>

<svelte:head>
	<title>{P.title} · wasm.fyi</title>
</svelte:head>

<div class="stack6">
	<PageHead title={P.title}>
		{#snippet sub()}{P.long}{/snippet}
	</PageHead>
	<div class="others">
		{#each PROPOSAL_IDS as id (id)}
			<a class="other" class:on={id === data.id} href={siteHref(`/${id}`)} aria-current={id === data.id ? 'page' : undefined}>{PROPS[id].title}</a>
		{/each}
	</div>
</div>

<div class="readiness" aria-label="Proposal ecosystem readiness">
	<div class="r-stats mono small">
		<span><strong class="fg">{readiness.y}/{readiness.total}</strong> supported by default</span>
		{#if readiness.f}<span>· <strong>{readiness.f}</strong> behind flag/plugin</span>{/if}
		{#if readiness.p}<span>· <strong>{readiness.p}</strong> partial</span>{/if}
		{#if readiness.n}<span>· {readiness.n} unsupported</span>{/if}
	</div>
	<div class="r-bar" aria-hidden="true">
		<span style:width="{(readiness.y / readiness.total) * 100}%" class="r-yes"></span>
		<span style:width="{(readiness.f / readiness.total) * 100}%" class="r-flag"></span>
		<span style:width="{(readiness.p / readiness.total) * 100}%" class="r-part"></span>
	</div>
</div>

<div class="tiles adoption">
	<div class="col">
		<span class="kicker">Status</span>
		{#each status as k (k.k)}
			<div class="kv"><span class="small fg3">{k.k}</span><span class="mono s12">{k.v}</span></div>
		{/each}
		<div class="hist">
			<span class="small fg3">Standardization history</span>
			{#each P.hist as [y, t] (y + t)}
				<div class="hrow"><span class="mono fg3">{y}</span><span>{t}</span></div>
			{/each}
		</div>
	</div>
	<div class="col">
		<span class="kicker">Browsers</span>
		{#if PF.b.some((v) => v && v !== '?')}
			{#each browsers as b (b.name)}
				<div class="srow"><span>{b.name}</span><span class="mono pill" style:background={b.bg} style:color={b.color}>{b.glyph} {b.text}</span></div>
			{/each}
		{:else}
			<p class="small fg3 nobrowser">{BROWSERS.join(', ')}: browser builds are not measured directly; see webassembly.org/features for browser rollout status.</p>
		{/if}
		<span class="kicker mt">Toolchains</span>
		{#each tools as t (t.name)}
			<div class="trow">
				<span>{t.name} <span class="mono micro fg3">{t.flag}</span></span>
				<span class="mono pill0" style:background={t.bg} style:color={t.color}>{t.glyph} {t.text}</span>
			</div>
		{/each}
	</div>
	<div class="col">
		<span class="kicker">Runtimes</span>
		{#each groups as g (g.label)}
			<div class="grp">
				<span class="small fg3">{g.glyph} {g.label}</span>
				<div class="rts">
					{#each g.items as { r, decl, meta } (r.id)}
						{@const tip = decl ? `${r.name}: ${meta?.label}${decl.flag ? ` (${decl.flag})` : ''}${decl.plugin ? ` (${decl.plugin})` : ''}${decl.note ? `\n${decl.note}` : ''}` : `Open ${r.name} runtime page`}
						<a class="rt" href={siteHref(`/runtimes/${r.id}`)} data-tip={tip}>{r.name}</a>
					{/each}
				</div>
			</div>
		{/each}
		<a class="link-quiet" href={siteHref('/features')}>Full feature test matrix →</a>
	</div>
</div>

<div class="spec-section">
	<span class="kicker">Spec conformance by test ({tests.length} {tests.length === 1 ? 'test' : 'tests'})</span>
	{#if tests.length}
		<MatrixTable
			label="Spec test"
			cols={engines}
			dragGroup="proposal-cols"
			align="center"
			labelWidth="240px"
			skeleton={!apiView.ready}
		>
			<FeatureCorpora family={data.id} ids={engines.map((e) => e.id)} />
		</MatrixTable>
	{:else}
		<p class="small fg3">Test cases are loaded dynamically from <code>corpora/features/manifest.json</code>. Open the <a href={siteHref('/features')}>Features matrix</a> to inspect live pass/fail results per engine.</p>
	{/if}
</div>

<style>
	.stack6 {
		display: flex;
		flex-direction: column;
		gap: 6px;
	}
	.s12 {
		font-size: 12px;
	}
	.others {
		display: flex;
		flex-wrap: wrap;
		gap: 4px;
	}
	.other {
		border: 1px solid var(--line2);
		padding: 1px 8px;
		font-size: 12px;
		color: var(--fg2);
		text-decoration: none;
	}
	.other.on {
		border-color: var(--fg2);
		background: var(--bg3);
	}
	.adoption {
		display: grid;
		grid-template-columns: repeat(3, minmax(0, 1fr));
		gap: 0;
		border: 1px solid var(--line);
		margin-top: 12px;
	}
	.col {
		padding: 14px 16px;
		display: flex;
		flex-direction: column;
		gap: 8px;
		border-right: 1px solid var(--line);
	}
	.col:last-child {
		border-right: none;
	}
	.kv,
	.srow,
	.trow {
		display: flex;
		justify-content: space-between;
		gap: 10px;
		align-items: baseline;
		font-size: 12px;
	}
	.hist {
		display: flex;
		flex-direction: column;
		gap: 4px;
		margin-top: 6px;
		padding-top: 8px;
		border-top: 1px solid var(--line);
	}
	.hrow {
		display: flex;
		gap: 10px;
		font-size: 12px;
	}
	.mt {
		margin-top: 8px;
	}
	.pill,
	.pill0 {
		padding: 1px 6px;
		font-size: 11px;
	}
	.grp {
		display: flex;
		flex-direction: column;
		gap: 4px;
	}
	.rts {
		display: flex;
		flex-wrap: wrap;
		gap: 4px;
	}
	.rt {
		border: 1px solid var(--line2);
		padding: 1px 7px;
		font-size: 12px;
		color: var(--fg);
		text-decoration: none;
	}
	.rt:hover {
		border-color: var(--fg3);
		background: var(--hover);
	}
	.readiness {
		display: flex;
		flex-direction: column;
		gap: 6px;
		padding: 10px 14px;
		border: 1px solid var(--line);
		background: var(--bg2);
	}
	.r-stats {
		display: flex;
		flex-wrap: wrap;
		gap: 4px 10px;
		color: var(--fg2);
	}
	.fg {
		color: var(--fg);
	}
	.r-bar {
		display: flex;
		height: 5px;
		background: var(--bg3);
		overflow: hidden;
	}
	.r-yes {
		background: oklch(0.76 0.13 160 / 0.85);
	}
	.r-flag {
		background: oklch(0.76 0.13 160 / 0.45);
	}
	.r-part {
		background: var(--fg3);
	}
	.link-quiet {
		margin-top: auto;
		font-size: 12px;
		color: var(--fg2);
		text-decoration: underline;
	}
	.nobrowser {
		margin: 0;
		line-height: 1.5;
	}
	.spec-section {
		margin-top: 8px;
		display: flex;
		flex-direction: column;
		gap: 8px;
	}
	@media (max-width: 820px) {
		.adoption {
			grid-template-columns: 1fr;
		}
		.col {
			border-right: none;
			border-bottom: 1px solid var(--line);
		}
		.col:last-child {
			border-bottom: none;
		}
	}
</style>
