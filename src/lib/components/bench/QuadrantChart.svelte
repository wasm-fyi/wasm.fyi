<script lang="ts">
	/**
	 * Full-width trade-off scatter plot (Quadrant chart):
	 * - Top-right is always better (faster X, faster steady execution Y).
	 * - Real numeric log/linear axis ticks + hairline gridlines + median crosshairs.
	 * - 2D multi-slot label placement with subtle leader lines so labels never collide.
	 * - Optional Pareto frontier toggle (off by default).
	 * - Synced with ui.hoveredEngine (ScopeBar ↔ chart hover highlighting).
	 */
	import { goto } from '$app/navigation';
	import Seg from '$lib/components/Seg.svelte';
	import { CFG } from '$lib/data/runtimes';
	import { fmtU } from '$lib/format';
	import { siteHref } from '$lib/links';
	import { absOf, combinedLatency, compileExcluded, isVisible } from '$lib/model';
	import { featureSupport } from '$lib/feature-leaders';
	import { ui } from '$lib/state.svelte';
	import { tipCard, tipWho } from '$lib/tip';

	type PresetId = 'compile-exec' | 'startup-exec' | 'mem-exec' | 'feat-exec';

	interface Preset {
		id: PresetId;
		label: string;
		xAxis: string;
		yAxis: string;
		xSlow: string;
		xFast: string;
		ySlow: string;
		yFast: string;
		xHigherBetter: boolean;
		xLog: boolean;
		fmtX: (v: number) => string;
		fmtY: (v: number) => string;
	}

	const PRESETS: Preset[] = [
		{
			id: 'compile-exec',
			label: 'Compilation vs. Execution',
			xAxis: 'Compilation latency (log)',
			yAxis: 'Steady execution (log)',
			xSlow: '← Slower load',
			xFast: 'Faster load →',
			ySlow: 'Slower exec',
			yFast: 'Faster exec ↑',
			xHigherBetter: false,
			xLog: true,
			fmtX: (v) => fmtU(v, 'ms'),
			fmtY: (v) => fmtU(v, 'ms')
		},
		{
			id: 'startup-exec',
			label: 'Startup vs. Execution',
			xAxis: 'Startup latency (log)',
			yAxis: 'Steady execution (log)',
			xSlow: '← Slower startup',
			xFast: 'Faster startup →',
			ySlow: 'Slower exec',
			yFast: 'Faster exec ↑',
			xHigherBetter: false,
			xLog: true,
			fmtX: (v) => fmtU(v, 'ms'),
			fmtY: (v) => fmtU(v, 'ms')
		},
		{
			id: 'mem-exec',
			label: 'Memory vs. Execution',
			xAxis: 'Peak RSS memory (log)',
			yAxis: 'Steady execution (log)',
			xSlow: '← Higher memory',
			xFast: 'Lower memory →',
			ySlow: 'Slower exec',
			yFast: 'Faster exec ↑',
			xHigherBetter: false,
			xLog: true,
			fmtX: (v) => fmtU(v, 'MiB'),
			fmtY: (v) => fmtU(v, 'ms')
		},
		{
			id: 'feat-exec',
			label: 'Features vs. Execution',
			xAxis: 'Spec test pass rate',
			yAxis: 'Steady execution (log)',
			xSlow: '← Fewer features',
			xFast: 'More features →',
			ySlow: 'Slower exec',
			yFast: 'Faster exec ↑',
			xHigherBetter: true,
			xLog: false,
			fmtX: (v) => `${Math.round(v)}%`,
			fmtY: (v) => fmtU(v, 'ms')
		}
	];

	const PRESET_OPTS: [PresetId, string][] = PRESETS.map((p) => [p.id, p.label]);

	let presetId = $state<PresetId>('compile-exec');
	let showPareto = $state(false);
	const preset = $derived(PRESETS.find((p) => p.id === presetId) ?? PRESETS[0]);
	const hovered = $derived(ui.hoveredEngine);

	// Wide aspect ratio filling the full container cleanly.
	const W = 1120;
	const H = 400;
	const PL = 74;
	const PR = 24;
	const PT = 22;
	const PB = 52;
	const PW = W - PL - PR;
	const PH = H - PT - PB;

	const plot = $derived.by(() => {
		const s = ui.scope;
		const p = preset;
		const featMap =
			p.id === 'feat-exec'
				? new Map(featureSupport(s).engines.map((e) => [e.c.rt, e.rate * 100]))
				: null;

		const raw: { c: (typeof CFG)[number]; x: number; y: number }[] = [];
		for (const c of CFG) {
			if (!isVisible(s, c)) continue;
			const y = absOf(s, 'lat', c.id, 3)?.v ?? null;
			if (y == null || !Number.isFinite(y) || y <= 0) continue;

			let x: number | null = null;
			if (p.id === 'compile-exec') {
				if (compileExcluded(s, c, 'compile')) continue;
				x = absOf(s, 'lat', c.id, 0)?.v ?? null;
			} else if (p.id === 'startup-exec') {
				x = combinedLatency(s, c, [0, 1])?.total ?? null;
			} else if (p.id === 'mem-exec') {
				x = absOf(s, 'mem', c.id, 2)?.v ?? absOf(s, 'mem', c.id, 3)?.v ?? null;
			} else {
				const rate = featMap?.get(c.rt);
				x = rate != null ? rate : null;
			}
			if (x == null || !Number.isFinite(x) || (p.xLog && x <= 0)) continue;
			raw.push({ c, x, y });
		}

		if (raw.length < 2) return null;

		const tx = (v: number) => (p.xLog ? Math.log10(v) : v);
		const ty = (v: number) => Math.log10(v);
		const xs = raw.map((d) => tx(d.x));
		const ys = raw.map((d) => ty(d.y));
		const xMin = p.xLog ? Math.min(...xs) : 0;
		const xMax = p.xLog ? Math.max(...xs) : 100;
		const yMin = Math.min(...ys);
		const yMax = Math.max(...ys);
		const xPad = p.xLog ? Math.max((xMax - xMin) * 0.12, 0.18) : 6;
		const yPad = Math.max((yMax - yMin) * 0.16, 0.16);

		const xLo = xMin - xPad;
		const xHi = xMax + xPad;
		const yLo = yMin - yPad;
		const yHi = yMax + yPad;

		// Right = better X; Top = better Y (lower latency).
		const toX = (v: number) => {
			const norm = (tx(v) - xLo) / (xHi - xLo || 1);
			const directed = p.xHigherBetter ? norm : 1 - norm;
			return PL + directed * PW;
		};
		const toY = (v: number) => {
			const norm = (ty(v) - yLo) / (yHi - yLo || 1);
			return PT + norm * PH;
		};

		// Numeric axis ticks
		const xTicks: { pos: number; label: string }[] = [];
		if (p.xLog) {
			for (let e = Math.ceil(xLo); e <= Math.floor(xHi); e++) {
				const val = 10 ** e;
				const pos = toX(val);
				if (pos >= PL + 12 && pos <= W - PR - 12) xTicks.push({ pos, label: p.fmtX(val) });
			}
		} else {
			for (const pct of [0, 25, 50, 75, 100]) {
				xTicks.push({ pos: toX(pct), label: `${pct}%` });
			}
		}
		const yTicks: { pos: number; label: string }[] = [];
		for (let e = Math.ceil(yLo); e <= Math.floor(yHi); e++) {
			const val = 10 ** e;
			const pos = toY(val);
			if (pos >= PT + 10 && pos <= H - PB - 10) yTicks.push({ pos, label: p.fmtY(val) });
		}

		// Median crosshairs
		const sortedX = [...xs].sort((a, b) => a - b);
		const sortedY = [...ys].sort((a, b) => a - b);
		const medX = sortedX[Math.floor(sortedX.length / 2)];
		const medY = sortedY[Math.floor(sortedY.length / 2)];
		const cx = PL + (p.xHigherBetter ? (medX - xLo) / (xHi - xLo || 1) : 1 - (medX - xLo) / (xHi - xLo || 1)) * PW;
		const cy = PT + ((medY - yLo) / (yHi - yLo || 1)) * PH;

		// Pareto frontier: non-dominated points
		const isBetterX = (a: number, b: number) => (p.xHigherBetter ? a >= b : a <= b);
		const isStrictX = (a: number, b: number) => (p.xHigherBetter ? a > b : a < b);
		const paretoSet = new Set<string>();
		for (const d of raw) {
			const dominated = raw.some(
				(o) => o.c.id !== d.c.id && isBetterX(o.x, d.x) && o.y <= d.y && (isStrictX(o.x, d.x) || o.y < d.y)
			);
			if (!dominated) paretoSet.add(d.c.id);
		}

		const pts = raw.map((d) => {
			const px = toX(d.x);
			const py = toY(d.y);
			const label = `${d.c.rt} ${d.c.be}`.trim();
			const onPareto = paretoSet.has(d.c.id);
			return {
				c: d.c,
				x: d.x,
				y: d.y,
				px,
				py,
				lx: px,
				ly: py - 12,
				anchor: 'middle' as 'start' | 'middle' | 'end',
				leader: false,
				label,
				onPareto,
				tip: tipCard({
					title: p.label,
					who: tipWho(d.c),
					value: p.fmtY(d.y),
					sub: p.yAxis.toLowerCase(),
					stats: [
						[p.xAxis.toLowerCase(), p.fmtX(d.x)],
						[p.yAxis.toLowerCase(), p.fmtY(d.y)],
						...(onPareto ? ([['frontier', 'Pareto optimal']] as [string, string][]) : [])
					],
					action: 'open runtime page'
				})
			};
		});

		// 2D multi-slot label placement with collision avoidance & leader lines.
		type Box = { x0: number; x1: number; y0: number; y1: number };
		const boxes: Box[] = [
			// Dot exclusion zones
			...pts.map((pt) => ({ x0: pt.px - 8, x1: pt.px + 8, y0: pt.py - 8, y1: pt.py + 8 })),
			// Top-right "Best" badge exclusion zone
			{ x0: W - PR - 140, x1: W - PR, y0: PT, y1: PT + 22 }
		];

		const collides = (b: Box) =>
			b.x0 < PL + 4 ||
			b.x1 > W - PR - 4 ||
			b.y0 < PT + 4 ||
			b.y1 > H - PB - 4 ||
			boxes.some((o) => b.x0 < o.x1 && b.x1 > o.x0 && b.y0 < o.y1 && b.y1 > o.y0);

		const sortedPts = [...pts].sort((a, b) => (a.onPareto === b.onPareto ? a.py - b.py : a.onPareto ? -1 : 1));
		for (const pt of sortedPts) {
			const w = pt.label.length * 6.8 + 10;
			const h = 15;
			// Try 14 radial slots around (px, py): near first, then further out with leader line.
			const candidates: { lx: number; ly: number; anchor: 'start' | 'middle' | 'end'; dist: number }[] = [
				{ lx: pt.px + 10, ly: pt.py + 4, anchor: 'start', dist: 10 },
				{ lx: pt.px, ly: pt.py - 11, anchor: 'middle', dist: 11 },
				{ lx: pt.px, ly: pt.py + 19, anchor: 'middle', dist: 15 },
				{ lx: pt.px - 10, ly: pt.py + 4, anchor: 'end', dist: 10 },
				{ lx: pt.px + 12, ly: pt.py - 12, anchor: 'start', dist: 17 },
				{ lx: pt.px - 12, ly: pt.py - 12, anchor: 'end', dist: 17 },
				{ lx: pt.px + 12, ly: pt.py + 20, anchor: 'start', dist: 19 },
				{ lx: pt.px - 12, ly: pt.py + 20, anchor: 'end', dist: 19 },
				{ lx: pt.px, ly: pt.py - 26, anchor: 'middle', dist: 26 },
				{ lx: pt.px, ly: pt.py + 34, anchor: 'middle', dist: 30 },
				{ lx: pt.px + 26, ly: pt.py - 22, anchor: 'start', dist: 34 },
				{ lx: pt.px - 26, ly: pt.py - 22, anchor: 'end', dist: 34 },
				{ lx: pt.px + 26, ly: pt.py + 30, anchor: 'start', dist: 36 },
				{ lx: pt.px - 26, ly: pt.py + 30, anchor: 'end', dist: 36 }
			];

			const makeBox = (c: { lx: number; ly: number; anchor: 'start' | 'middle' | 'end' }): Box => {
				const x0 = c.anchor === 'end' ? c.lx - w : c.anchor === 'start' ? c.lx : c.lx - w / 2;
				return { x0, x1: x0 + w, y0: c.ly - h + 3, y1: c.ly + 3 };
			};

			let chosen = candidates[0];
			let chosenBox = makeBox(chosen);
			for (const cand of candidates) {
				const b = makeBox(cand);
				if (!collides(b)) {
					chosen = cand;
					chosenBox = b;
					break;
				}
			}
			pt.lx = chosen.lx;
			pt.ly = chosen.ly;
			pt.anchor = chosen.anchor;
			pt.leader = chosen.dist >= 22;
			boxes.push(chosenBox);
		}

		const paretoLine = pts
			.filter((pt) => pt.onPareto)
			.sort((a, b) => a.px - b.px)
			.map((pt) => `${pt.px.toFixed(1)},${pt.py.toFixed(1)}`)
			.join(' ');

		return { pts, cx, cy, paretoLine, xTicks, yTicks };
	});
</script>

{#if plot}
	<section class="quad" aria-labelledby="quad-title">
		<div class="qbar">
			<div class="qhead">
				<h2 id="quad-title">Trade-offs</h2>
				<span class="small fg3">
					Top-right is best{showPareto ? ' · dashed line marks the Pareto frontier' : ''} · click any runtime for its full profile
				</span>
			</div>
			<div class="qctl">
				<Seg options={PRESET_OPTS} value={presetId} onselect={(v) => (presetId = v)} size="sm" label="Trade-off axes" />
				<button
					class="pareto-btn mono"
					class:on={showPareto}
					aria-pressed={showPareto}
					onclick={() => (showPareto = !showPareto)}
					data-tip="Highlight non-dominated (Pareto optimal) runtimes"
				>
					Pareto
				</button>
			</div>
		</div>

		<div class="qwrap">
			<svg viewBox="0 0 {W} {H}" role="img" aria-label="{preset.label} scatter plot">
				<!-- Plot frame -->
				<rect x={PL} y={PT} width={PW} height={PH} class="frame" />

				<!-- Subtle best-quadrant tint (top-right) -->
				<rect x={plot.cx} y={PT} width={W - PR - plot.cx} height={plot.cy - PT} class="best-quad" />

				<!-- Numeric gridlines -->
				{#each plot.xTicks as t (t.pos)}
					<line x1={t.pos} y1={PT} x2={t.pos} y2={H - PB} class="grid" />
					<text x={t.pos} y={H - PB + 16} text-anchor="middle" class="tick-lbl mono">{t.label}</text>
				{/each}
				{#each plot.yTicks as t (t.pos)}
					<line x1={PL} y1={t.pos} x2={W - PR} y2={t.pos} class="grid" />
					<text x={PL - 9} y={t.pos + 3.5} text-anchor="end" class="tick-lbl mono">{t.label}</text>
				{/each}

				<!-- Median crosshairs -->
				<line x1={plot.cx} y1={PT} x2={plot.cx} y2={H - PB} class="cross" />
				<line x1={PL} y1={plot.cy} x2={W - PR} y2={plot.cy} class="cross" />

				<!-- Subtle "Best" tag inside top-right corner -->
				<text x={W - PR - 10} y={PT + 16} text-anchor="end" class="best-tag mono">BEST QUADRANT ↗</text>

				<!-- X-axis directional cues & centered title -->
				<text x={PL} y={H - 10} text-anchor="start" class="dir-lbl">{preset.xSlow}</text>
				<text x={PL + PW / 2} y={H - 10} text-anchor="middle" class="axis-title">{preset.xAxis}</text>
				<text x={W - PR} y={H - 10} text-anchor="end" class="dir-lbl">{preset.xFast}</text>

				<!-- Y-axis centered vertical title -->
				<text
					x="16"
					y={PT + PH / 2}
					text-anchor="middle"
					transform="rotate(-90 16 {PT + PH / 2})"
					class="axis-title"
				>
					{preset.yAxis} · {preset.yFast}
				</text>

				<!-- Pareto frontier (off by default) -->
				{#if showPareto && plot.paretoLine}
					<polyline points={plot.paretoLine} class="pareto-line" />
				{/if}

				<!-- Leader lines (drawn beneath dots & labels) -->
				{#each plot.pts as pt (pt.c.id)}
					{#if pt.leader}
						<line
							x1={pt.px}
							y1={pt.py}
							x2={pt.lx}
							y2={pt.ly - 4}
							class="leader"
							class:dim={hovered != null && hovered !== pt.c.id}
						/>
					{/if}
				{/each}

				<!-- Runtime dots + labels -->
				{#each plot.pts as pt (pt.c.id)}
					{@const isHi = hovered === pt.c.id}
					{@const isDim = hovered != null && hovered !== pt.c.id}
					<g
						class="pt"
						class:pareto={showPareto && pt.onPareto}
						class:hi={isHi}
						class:dim={isDim}
						role="button"
						tabindex="0"
						aria-label="{pt.label}: {preset.fmtX(pt.x)}, {preset.fmtY(pt.y)}"
						data-tip={pt.tip}
						onpointerenter={() => (ui.hoveredEngine = pt.c.id)}
						onpointerleave={() => { if (ui.hoveredEngine === pt.c.id) ui.hoveredEngine = null; }}
						onclick={() => goto(siteHref(`/runtimes/${pt.c.rt}`))}
						onkeydown={(e) => {
							if (e.key === 'Enter' || e.key === ' ') {
								e.preventDefault();
								goto(siteHref(`/runtimes/${pt.c.rt}`));
							}
						}}
					>
						{#if (showPareto && pt.onPareto) || isHi}
							<circle cx={pt.px} cy={pt.py} r={isHi ? 10 : 8.5} class="halo" style:stroke={pt.c.col} />
						{/if}
						<circle
							cx={pt.px}
							cy={pt.py}
							r={isHi ? 6 : 5}
							fill={pt.c.hollow ? 'var(--bg)' : pt.c.col}
							stroke={pt.c.col}
							stroke-width={pt.c.hollow ? 2 : 1.5}
						/>
						<text
							x={pt.lx}
							y={pt.ly}
							text-anchor={pt.anchor}
							class="pt-lbl mono"
							class:strong={(showPareto && pt.onPareto) || isHi}
						>
							{pt.label}
						</text>
					</g>
				{/each}
			</svg>
		</div>
	</section>
{/if}

<style>
	.quad {
		display: flex;
		flex-direction: column;
		gap: 8px;
	}
	.qbar {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 8px 14px;
	}
	.qhead {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: 4px 10px;
	}
	h2 {
		font-size: 14px;
		font-weight: 600;
	}
	.qctl {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 8px;
	}
	.pareto-btn {
		padding: 3px 9px;
		font-size: 11px;
		border: 1px solid var(--line2);
		background: var(--bg2);
		color: var(--fg3);
		cursor: pointer;
	}
	.pareto-btn:hover {
		color: var(--fg);
		border-color: var(--fg3);
	}
	.pareto-btn.on {
		color: var(--fg);
		border-color: var(--fg2);
		background: var(--bg3);
	}
	.qwrap {
		border: 1px solid var(--line);
		background: var(--bg2);
		padding: 10px 12px 6px;
		overflow: hidden;
	}
	svg {
		display: block;
		width: 100%;
		height: auto;
	}
	.frame {
		fill: var(--bg);
		stroke: var(--line2);
		stroke-width: 1;
	}
	.best-quad {
		fill: color-mix(in srgb, var(--st-ok) 5%, transparent);
	}
	.grid {
		stroke: var(--line);
		stroke-width: 1;
		opacity: 0.55;
	}
	.cross {
		stroke: var(--line2);
		stroke-width: 1;
		stroke-dasharray: 4 4;
	}
	.tick-lbl {
		font-size: 10px;
		fill: var(--fg3);
	}
	.axis-title {
		font-size: 11px;
		font-weight: 500;
		fill: var(--fg2);
	}
	.dir-lbl {
		font-size: 10.5px;
		fill: var(--fg3);
	}
	.best-tag {
		font-size: 9.5px;
		letter-spacing: 0.06em;
		fill: var(--fg3);
		opacity: 0.7;
	}
	.pareto-line {
		fill: none;
		stroke: var(--fg3);
		stroke-width: 1.25;
		stroke-dasharray: 5 4;
		opacity: 0.7;
	}
	.leader {
		stroke: var(--line2);
		stroke-width: 1;
		opacity: 0.75;
		transition: opacity 0.12s ease;
	}
	.leader.dim {
		opacity: 0.15;
	}
	.pt {
		cursor: pointer;
		outline: none;
		transition: opacity 0.12s ease;
	}
	.pt.dim {
		opacity: 0.22;
	}
	.halo {
		fill: none;
		stroke-width: 1.25;
		opacity: 0.45;
	}
	.pt-lbl {
		font-size: 10.5px;
		fill: var(--fg2);
		paint-order: stroke;
		stroke: var(--bg);
		stroke-width: 3.5px;
		stroke-linejoin: round;
	}
	.pt-lbl.strong,
	.pt:hover .pt-lbl,
	.pt:focus-visible .pt-lbl {
		fill: var(--fg);
		font-weight: 600;
	}
</style>
