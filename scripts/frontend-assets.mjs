import { mkdir, copyFile, cp, writeFile, rm } from 'node:fs/promises';
import { resolve } from 'node:path';

const basePath = (process.env.BASE_PATH || '').replace(/\/$/, '');
const publicRoot = `https://wasm.fyi${basePath}/`;

const output = resolve('.wasmfyi/frontend-assets');
await mkdir(output, { recursive: true });
for (const name of ['favicon.svg']) {
	await copyFile(resolve('static', name), resolve(output, name));
}
await cp(resolve('static/brand'), resolve(output, 'brand'), { recursive: true });
await cp(resolve('static/fonts'), resolve(output, 'fonts'), { recursive: true });
await copyFile(resolve('static/install.sh'), resolve(output, 'install.sh'));
await writeFile(resolve(output, 'robots.txt'), `User-agent: *\nAllow: /\nSitemap: ${publicRoot}sitemap.xml\n`);
await writeFile(
	resolve(output, 'llms.txt'),
	`# wasm.fyi\n\nGET /api/v1/index.json discovers machines, adapters, corpora, and endpoints. GET /api/v1/summary/{machine}.json returns category-weighted geomean ratios, 95% bootstrap CIs, rank intervals, and W/L/T counts. GET /api/v1/raw/{machine}/{engine}.json downloads raw per-launch timing samples.\n`,
);
await copyFile(resolve(output, 'llms.txt'), resolve(output, 'llms-full.txt'));
await writeFile(
	resolve(output, 'sitemap.xml'),
	'<?xml version="1.0" encoding="UTF-8"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">' +
		['', 'benchmarks/', 'history/', 'features/', 'simd/', 'gc/', 'memory64/', 'threads/']
			.map((p) => `<url><loc>${publicRoot}${p}</loc></url>`)
			.join('') +
		'</urlset>',
);

const marker = resolve(output, 'baked-pages.json');
if (process.env.WASMFYI_PRERENDER_API_ORIGIN) {
	await writeFile(
		marker,
		JSON.stringify({
			schema: 1,
			routes: ['/', '/benchmarks', '/features', '/history', '/health', '/compare', '/simd', '/gc', '/memory64', '/threads'],
		}),
	);
} else {
	await rm(marker, { force: true });
}
