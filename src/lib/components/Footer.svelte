<script lang="ts">
	import Brand from '$lib/components/Brand.svelte';
	import { hideWagoInUI } from '$lib/data/adapters';
	import { siteHref } from '$lib/links';
</script>

<footer>
	<div class="col">
		<span class="brand"><Brand /></span>
		<span class="fg3 s12">The reference for WebAssembly runtimes.</span>
		<span class="small fg3">Production-safe adapters · source-built Wasm 1.0 corpora · public raw samples.</span>
	</div>
	<div class="col">
		<span class="eyebrow">Data</span>
		<a href={siteHref(`/benchmarks`)}>Benchmarks</a>
		<a href={siteHref(`/features`)}>Features</a>
		<a href={siteHref(`/runtimes`)}>Runtimes</a>
		<a href={siteHref(`/compare`)}>Compare</a>
	</div>
	<div class="col">
		<span class="eyebrow">Proposals</span>
		<a href={siteHref(`/simd`)}>SIMD</a>
		<a href={siteHref(`/gc`)}>WasmGC</a>
		<a href={siteHref(`/memory64`)}>Memory64</a>
		<a href={siteHref(`/threads`)}>Threads</a>
	</div>
	<div class="col">
		<span class="eyebrow">Project</span>
		<a href="https://github.com/wasm-fyi/wasm.fyi/blob/main/GOVERNANCE.md">Governance &amp; Methodology</a>
		<a href="https://github.com/wasm-fyi/wasm.fyi/blob/main/README.md">Contribute</a>
		<a href="https://github.com/wasm-fyi/wasm.fyi">GitHub</a>
		<a href="https://github.com/sponsors/JairusSW">Sponsor</a>
		<a href={siteHref('/llms.txt')}>LLM reference</a>
		<a href={'/api/platforms'}>Machine-readable data</a>
		<a href={siteHref('/health')}>Status</a>
	</div>
	<div class="footer-meta">
		<p class="disclosure">
			<strong>Disclosure &amp; bias mitigation:</strong> wasm.fyi is created and maintained by Jairus Tanaka{#if !hideWagoInUI()}, who is also the author of <a href="https://wago.sh">Wago</a>{/if}. To mitigate benchmark bias, all runtimes run on a single production-safe track with strict IEEE-754 floating-point, bit-for-bit oracle verification, public raw per-launch data (<a href="https://github.com/wasm-fyi/data">wasm-fyi/data</a>), semantics-preserving bytecode diversification (<a href="https://github.com/wasm-fyi/ocorp">ocorp</a>), and a private blind-holdout corpus (<strong>scorp</strong>). See <a href="https://github.com/wasm-fyi/wasm.fyi/blob/main/GOVERNANCE.md#how-we-mitigate-benchmark-bias">Governance &amp; Bias Mitigation</a>.
		</p>
		<p class="sponsor-note">
			💖 wasm.fyi is built and run free of charge. If it's useful to you or your company, or you'd like it to keep going,
			<em>please</em> consider <a href="https://github.com/sponsors/JairusSW">sponsoring</a>. It'd truly mean the world.
		</p>
	</div>
</footer>

<style>
	footer {
		border-top: 1px solid var(--line);
		padding: 28px max(var(--gutter), env(safe-area-inset-right)) max(36px, env(safe-area-inset-bottom)) max(var(--gutter), env(safe-area-inset-left));
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(160px, 1fr));
		gap: 20px;
		font-size: 13px;
	}
	.col {
		display: flex;
		flex-direction: column;
		gap: 6px;
	}
	.brand {
		font-weight: 600;
		font-size: 14px;
	}
	.s12 {
		font-size: 12px;
	}
	.eyebrow {
		font-size: 11px;
		color: var(--fg3);
		text-transform: uppercase;
		letter-spacing: 0.08em;
	}
	a {
		color: var(--fg2);
		text-decoration: none;
	}
	a:hover {
		color: var(--fg);
	}
	.footer-meta {
		grid-column: 1 / -1;
		display: flex;
		flex-direction: column;
		gap: 10px;
		padding-top: 16px;
		border-top: 1px solid var(--line);
	}
	.disclosure,
	.sponsor-note {
		margin: 0;
		font-size: 12px;
		line-height: 1.55;
		color: var(--fg2);
	}
	.disclosure strong {
		color: var(--fg);
		font-weight: 600;
	}
	.disclosure a,
	.sponsor-note a {
		color: var(--fg);
		text-decoration: underline;
		text-decoration-color: var(--line2);
		text-underline-offset: 3px;
	}
	.disclosure a:hover,
	.sponsor-note a:hover {
		color: #db61a2;
	}
	@media (max-width: 720px) {
		footer {
			grid-template-columns: 1fr 1fr;
			padding: 24px max(16px, env(safe-area-inset-right)) max(28px, env(safe-area-inset-bottom)) max(16px, env(safe-area-inset-left));
			gap: 22px 16px;
		}
		.col {
			gap: 2px;
		}
		a {
			padding: 5px 0;
		}
	}
</style>
