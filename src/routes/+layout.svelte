<script lang="ts">
	import '@fontsource/ibm-plex-sans/400.css';
	import '@fontsource/ibm-plex-sans/500.css';
	import '@fontsource/ibm-plex-sans/600.css';
	import '@fontsource/ibm-plex-mono/400.css';
	import '@fontsource/ibm-plex-mono/500.css';
	import '@fontsource/ibm-plex-mono/600.css';
	import '../app.css';
	import { base } from '$app/paths';
	import { SITE_ORIGIN } from '$lib/site';
	import { OG_HEIGHT, OG_WIDTH, ogFor } from '$lib/og';
	import { browser } from '$app/environment';
	import { afterNavigate, beforeNavigate } from '$app/navigation';
	import { goto, replaceState } from '$lib/navigation';
	import { page } from '$app/state';
	import LazyDrawer from '$lib/components/LazyDrawer.svelte';
	import Footer from '$lib/components/Footer.svelte';
	import Header from '$lib/components/Header.svelte';
	import ScopeBar from '$lib/components/ScopeBar.svelte';
	import Tooltip from '$lib/components/Tooltip.svelte';
	import { hideWagoInUI } from '$lib/data/adapters';
	import { OTM_KEYS } from '$lib/data/snapshot';
	import { PROPOSAL_IDS } from '$lib/links';
	import { ui } from '$lib/state.svelte';
	import { onMount, untrack } from 'svelte';
	import { preferredMachine } from '$lib/preferred-machine';
	import { animateFavicon } from '$lib/favicon';
	import {decodeBakedSeed} from '$lib/api/baked-codec';
 import {connectSite,closeSite,activatePageSeed,apiView,aggregateKey,loadHistory,loadOverview,loadOverviews} from '$lib/api/controller.svelte';

	let { children, data } = $props();
 // Run before rendering children, on both prerender and hydration.
 function activateInitialSeed(){if(data.pageSeed)activatePageSeed(decodeBakedSeed(data.pageSeed))}
 activateInitialSeed();
 // Later navigations carry the next page's baked seed in its route data.
 let activeSeed=untrack(()=>data.pageSeed);
 $effect.pre(()=>{const seed=data.pageSeed;if(!seed||seed===activeSeed)return;activeSeed=seed;untrack(()=>activatePageSeed(decodeBakedSeed(seed)))});

	// Share-card text and image for this page (see src/lib/og.ts).
	const og = $derived(ogFor(page.route.id, page.params));
	// `base` is relative during SSR; resolve it against the page URL for an absolute path.
	const ogImage = $derived(SITE_ORIGIN + new URL(base + '/og/' + og.slug + '.png', page.url).pathname);
	const datasetLdJson = JSON.stringify({
		'@context': 'https://schema.org',
		'@type': 'Dataset',
		name: 'wasm.fyi — WebAssembly Runtime Benchmark & Feature Support Dataset',
		description:
			'Open, source-built, reproducible WebAssembly runtime benchmarks (150 public pure Wasm 1.0 MVP workloads + 150 private blind-holdout scorp workloads = 300 workloads total, plus separate host-call FFI tests) and Wasm 1.0/2.0/3.0 feature support across bare-metal ARM64 and x86-64 hosts.',
		url: SITE_ORIGIN + '/',
		license: 'https://www.apache.org/licenses/LICENSE-2.0',
		isAccessibleForFree: true,
		creator: { '@type': 'Organization', name: 'wasm-fyi', url: 'https://github.com/wasm-fyi' },
		keywords: ['WebAssembly', 'Wasm', 'benchmarks', 'runtime', 'JIT', 'AOT', 'interpreter', 'Wasmtime', 'V8', ...(hideWagoInUI() ? [] : ['Wago']), 'Wazero'],
		distribution: [
			{ '@type': 'DataDownload', encodingFormat: 'application/json', contentUrl: SITE_ORIGIN + '/api/v1/index.json' },
			{ '@type': 'DataDownload', encodingFormat: 'application/json', contentUrl: SITE_ORIGIN + '/api/v1/corpora.json' },
			{ '@type': 'DataDownload', encodingFormat: 'application/openapi+json', contentUrl: SITE_ORIGIN + '/openapi.json' },
			{ '@type': 'DataDownload', encodingFormat: 'text/plain', contentUrl: SITE_ORIGIN + '/llms.txt' }
		]
	});

	const SCOPED = ['/benchmarks', '/bench/[...id]', '/features', '/[proposal=proposal]', '/runtimes', '/runtimes/[id]', '/compare'];
	const showScope = $derived(SCOPED.includes(page.route.id ?? ''));

	// URL ⇄ state. Reading happens after each navigation; writing mirrors state
	// changes back into the address bar without adding history entries.
	let synced = $state(false);
	let architectureReady = $state(false);
	beforeNavigate(() => (synced = false));
	afterNavigate(({ to }) => {
		if (browser && navigator.doNotTrack !== '1' && !(navigator as Navigator & {globalPrivacyControl?: boolean}).globalPrivacyControl && !location.pathname.startsWith('/dashboard') && page.status < 400 && (to?.route.id ?? page.route.id)) {
   // Unknown paths are not counted (the server rejects them), so not-found pages send nothing.
   let referrer='';try{referrer=document.referrer ? new URL(document.referrer).host : ''}catch{}
   const width=window.screen.width;const screenClass=width<768?'Mobile':width<1024?'Tablet':'Desktop';
   navigator.sendBeacon('/api/event',new Blob([JSON.stringify({path:location.pathname,referrer,screen:screenClass})],{type:'application/json'}));
  }
		// `to.route` is empty on the initial hydration, so use the settled page route.
		const routeId = to?.route.id ?? page.route.id;
		if (routeId) ui.loadFromUrl(to?.url ?? page.url, routeId);
		ui.drawer = null;
		synced = true;
	});
	$effect(() => {
		if (!browser || !synced || !architectureReady) return;
		const search = ui.toSearch(page.route.id);
		if (search !== location.search) replaceState(location.pathname + search + location.hash, page.state);
	});

 $effect(()=>{
  if(!browser||!synced||!architectureReady||(page.route.id==='/'||page.route.id==='/dashboard'||page.route.id==='/runs/[id]'))return;
  const machine=ui.machine;const route=page.route.id;const drawer=ui.drawer;ui.metric;ui.runtimeFilters.rules;
  if(apiView.ready)apiView.historyRevision;
  const scope={...ui.scope,machine,snapshot:ui.snap,metric:ui.metric},historyMetric=ui.otMetric;
  let active=true;
  // Resolve machine startup data before forming a history request. Deferring
  // also keeps the controller's internal state reads outside this effect.
  void Promise.resolve().then(async()=>{
   if(!active)return;
   await connectSite();
  });
  return ()=>{active=false};
 });

 $effect(()=>{
  if(!browser||!apiView.ready||(page.route.id==='/'||page.route.id==='/dashboard'||page.route.id==='/runs/[id]'))return;
  const route=page.route.id,scope={...ui.scope,machine:ui.machine,snapshot:ui.snap,metric:ui.metric};
  const metrics=['/benchmarks','/runtimes','/runtimes/[id]','/compare'].includes(route??'')?['compile','inst','first','steady','rssCompile','rssInst','rss','rssAverage']:[];
  const abort=new AbortController();const timer=setTimeout(()=>{void loadOverviews(scope,metrics as (import('$lib/data/types').MetricKey|'rssAverage')[],abort.signal).catch(error=>{if(!abort.signal.aborted)for(const metric of metrics)apiView.aggregateErrors[aggregateKey(scope,metric)]=String(error)})},80);
  return ()=>{clearTimeout(timer);abort.abort()};
 });


	onMount(() => {
		ui.theme = document.documentElement.dataset.theme === 'light' ? 'light' : 'dark';
		const deviceTheme = window.matchMedia('(prefers-color-scheme: dark)');
		const applyTheme = (theme: 'light' | 'dark') => {
			ui.theme = theme;
			document.documentElement.dataset.theme = theme;
			document.querySelector('meta[name="theme-color"]')?.setAttribute('content', theme === 'light' ? '#f6f6f4' : '#000000');
		};
		const followDeviceTheme = () => {
			if (!document.documentElement.dataset.themePreference) applyTheme(deviceTheme.matches ? 'dark' : 'light');
		};
		const syncTheme = (event: StorageEvent) => {
			if (event.key !== 'theme' && event.key !== null) return;
			if (event.newValue === 'light' || event.newValue === 'dark') {
				document.documentElement.dataset.themePreference = event.newValue;
				applyTheme(event.newValue);
			} else {
				delete document.documentElement.dataset.themePreference;
				followDeviceTheme();
			}
		};
		deviceTheme.addEventListener('change', followDeviceTheme);
		window.addEventListener('storage', syncTheme);
		// The production host injects head tags into the bare shell for crawlers; this
		// layout's own tags take over once hydrated. The <title> stays: Svelte retitles it.
		document.head.querySelectorAll('meta[data-wasmfyi-head],link[data-wasmfyi-head]').forEach((node)=>node.remove());
		let mounted=true;
		const stopFavicon=animateFavicon();
		const explicitMachine=new URL(location.href).searchParams.has('m');
		void (async()=>{
			if(!explicitMachine){
				const preferred=await preferredMachine(navigator);
				if(!mounted)return;
				if(!new URL(location.href).searchParams.has('m'))ui.machine=preferred;
			}
			if(mounted)architectureReady=true;
		})();
		const refresh=setInterval(()=>{if(page.route.id!=='/'&&page.route.id!=='/dashboard'&&page.route.id!=='/runs/[id]'&&document.visibilityState==='visible')void connectSite()},30000);
		// Prototype links used hash routes (#/benchmarks, #/bench/<id>, …).
		const h = location.hash;
		if (h.startsWith('#/')) {
			const [head, ...rest] = h.slice(2).split('/');
			const path =
				head === 'overview' || head === ''
					? '/'
					: head === 'compat'
						? '/features'
						: head === 'bench'
							? '/bench/' + rest.join('/')
							: PROPOSAL_IDS.includes(head as never) || ['benchmarks', 'history', 'features'].includes(head)
								? '/' + head
								: null;
			if (path) goto(path, { replaceState: true });
		}
		return ()=>{mounted=false;deviceTheme.removeEventListener('change', followDeviceTheme);window.removeEventListener('storage', syncTheme);clearInterval(refresh);stopFavicon();closeSite()};
	});

	function onkeydown(e: KeyboardEvent) {
		const tag = (e.target as HTMLElement | null)?.tagName;
		const typing = tag === 'INPUT' || tag === 'SELECT' || tag === 'TEXTAREA';
		if (typing || e.metaKey || e.ctrlKey || e.altKey) return;
		if (e.key === '/') {
			const el = document.getElementById('gsearch');
			if (el) {
				e.preventDefault();
				// On narrow layouts the field is folded behind a toggle that focuses it once shown.
				if (el.offsetParent) el.focus();
				else document.querySelector<HTMLButtonElement>('.search-toggle')?.click();
			}
		}
		const rid = page.route.id;
		if ((e.key === 'ArrowLeft' || e.key === 'ArrowRight') && rid === '/benchmarks' && !ui.drawer) {
			const i = OTM_KEYS.indexOf(ui.otMetric);
			ui.otMetric = OTM_KEYS[(i + (e.key === 'ArrowRight' ? 1 : -1) + OTM_KEYS.length) % OTM_KEYS.length];
		}
	}
</script>

<svelte:head>
	<meta name="description" content={og.description} />
	<link rel="canonical" href={SITE_ORIGIN + page.url.pathname} />
	<meta property="og:type" content="website" />
	<meta property="og:site_name" content="wasm.fyi" />
	<meta property="og:locale" content="en_US" />
	<meta property="og:url" content={SITE_ORIGIN + page.url.pathname} />
	<meta property="og:title" content={og.title} />
	<meta property="og:description" content={og.description} />
	<meta property="og:image" content={ogImage} />
	<meta property="og:image:type" content="image/png" />
	<meta property="og:image:width" content={String(OG_WIDTH)} />
	<meta property="og:image:height" content={String(OG_HEIGHT)} />
	<meta property="og:image:alt" content={og.title} />
	<meta name="twitter:card" content="summary_large_image" />
	<meta name="twitter:title" content={og.title} />
	<meta name="twitter:description" content={og.description} />
	<meta name="twitter:image" content={ogImage} />
	<meta name="twitter:image:alt" content={og.title} />
	<link rel="alternate" type="text/plain" title="LLM reference" href={base + '/llms.txt'} />
	<link rel="alternate" type="text/plain" title="Expanded LLM reference" href={base + '/llms-full.txt'} />
	<link rel="alternate" type="application/json" title="Machine-readable API index" href={base + '/api/v1/index.json'} />
	<link rel="alternate" type="application/openapi+json" title="OpenAPI 3.1 specification" href={base + '/openapi.json'} />
	<link rel="sitemap" type="application/xml" href={base + '/sitemap.xml'} />
	{@html '<script type="application/ld+json">' + datasetLdJson.replace(/</g, '\\u003c') + '<' + '/script>'}
</svelte:head>

<svelte:window {onkeydown} />

<a class="skip-link" href="#main-content">Skip to content</a>
<div class="frame">
	<Header />
	{#if showScope}<ScopeBar />{/if}
	<main id="main-content" tabindex="-1">
		{#if apiView.error}<p class="fg3 small">{apiView.error}</p>{/if}
		{@render children()}
	</main>
	<Footer />
</div>
<LazyDrawer />
<Tooltip />

<style>
  .skip-link { position:fixed;top:8px;left:20px;z-index:10000;padding:8px 12px;background:var(--bg);color:var(--fg);border:1px solid var(--line2);transform:translateY(-200%); }
  .skip-link:focus { transform:translateY(0); }
	.frame {
		min-height: calc(100vh / var(--zoom, 1));
		min-height: calc(100dvh / var(--zoom, 1));
		display: flex;
		flex-direction: column;
	}
	main {
		flex: 1;
		width: 100%;
		max-width: var(--content-max);
		margin: 0 auto;
		box-sizing: border-box;
		padding: 16px max(20px, env(safe-area-inset-right)) 48px max(20px, env(safe-area-inset-left));
		display: flex;
		flex-direction: column;
		gap: 18px;
		min-width: 0;
	}
	main:focus {
		outline: none;
	}
	@media (max-width: 720px) {
		main {
			padding: 14px max(16px, env(safe-area-inset-right)) 36px max(16px, env(safe-area-inset-left));
			gap: 16px;
		}
	}
</style>
