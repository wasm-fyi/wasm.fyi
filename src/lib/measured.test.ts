import { describe, expect, it } from 'vitest';
import { createHash } from 'node:crypto';
import { loadMeasuredSnapshot, measuredHistory, measuredMemory, measuredTiming, type MeasuredSnapshot, type MeasuredWeeklyHistory, type SnapshotEntry } from './measured';

// Controlled fixtures exercise collector rules independently of the deployed engines.
const item={id:'features/core-num/integer-multiply-add/1',sha256:'a'.repeat(64),work_unit:'call',units_per_invocation:1};
const ids=['wasmtime','wazero','v8-optimizing-only','wago'];
const feature:MeasuredSnapshot={id:'fixture',runId:'fixture-run',created:'2026-10-04T12:00:00Z',sourceReportSha256:'b'.repeat(64),host:{hostname:'fixture',os:'linux',arch:'amd64'},options:{launches:3},evidence:'fixture.json',evidenceSha256:'c'.repeat(64),
 runtimes:ids.map(id=>({id,file_sha256:{},description:{runtime:id,runtime_version:'1.0.0',backend:'compiler',effective_configuration:id==='wazero'?{compile_policy:'fresh uncached module per operation; verification outside timer'}:{flags:JSON.stringify(['--no-wasm-native-module-cache'])}}})),
 workloads:[item,{...item,id:'features/cm-async/future-stream-compile/1'}],
 summaries:ids.flatMap(runtime=>['compile','instantiate','first-call','steady'].map(scenario=>({runtime,workload:item.id,scenario,profile:'timing',outcomes:{ok:3},latency_status:'timing_pass',median_ns_per_operation:100,independent_launches:3,sample_count:6}))),
 memorySource:{id:'memory-fixture',note:'fixture'},codeSource:{id:'code-fixture',note:'fixture'},
 memory:ids.flatMap(runtime=>['compile','steady'].flatMap(scenario=>['host.js_heap.end','process.peak_rss'].map(metric=>({runtime,workload:item.id,scenario,metric,median_bytes:4096,independent_launches:3})))),
 codeRecords:ids.filter(id=>id!=='wazero').map(runtime=>({runtime,workload:item.id,status:'available',image_bytes:100}))};

describe('measured view boundary', () => {
 it('normalizes callback-loop latency and bounds while requiring long enough batches',()=>{
  const copy=structuredClone(feature), id='mechanisms/wasm-host-wasm-loop';
  copy.workloads.push({...item,id,work_unit:'wasm-host-wasm_cycle',units_per_invocation:1000000});
  copy.summaries.push({...copy.summaries[0],runtime:'wasmtime',workload:id,scenario:'steady',median_ns_per_operation:2000000,ci95_low:1500000,ci95_high:2500000,min_batch_elapsed_ns:500000});
  expect(measuredTiming(copy,'wasmtime',id,item.sha256,'steady')).toMatchObject({status:'ok',value:2,interval:[1.5,2.5],unit:'ns/cycle'});
  copy.summaries.at(-1)!.min_batch_elapsed_ns=499999;
  expect(measuredTiming(copy,'wasmtime',id,item.sha256,'steady').status).toBe('not-measured');
 });

	it('reads actual host-specific timing and keeps engine IDs distinct from preview slots', () => {
		const summary = feature.summaries.find(summary => summary.runtime === 'wasmtime' && summary.workload === item.id && summary.scenario === 'steady')!;
		const cell = measuredTiming(feature, 'wasmtime', item.id, item.sha256, 'steady');
		expect(cell.status).toBe('ok');
		if (cell.status === 'ok') { expect(cell.value).toBe(summary.median_ns_per_operation); expect(cell.unit).toBe('ns/invocation'); expect(cell.evidence.runId).toBe(feature.runId); }
		expect(measuredTiming(feature, 'A', item.id, item.sha256, 'steady').status).toBe('not-collected');
		expect(measuredTiming(feature, 'wasmtime', item.id, '0'.repeat(64), 'steady').status).toBe('not-collected');
	});

	it('withholds unaudited compile cache hits while preserving execution evidence', () => {
		for (const runtime of ['wazero', 'v8-optimizing-only']) {
			const copy = structuredClone(feature);
			const config = copy.runtimes.find(r => r.id === runtime)!;
			config.description.effective_configuration = {};
			expect(measuredTiming(copy, runtime, item.id, item.sha256, 'compile').status).toBe('not-measured');
			expect(measuredTiming(copy, runtime, item.id, item.sha256, 'steady').status).toBe('ok');
			config.description.effective_configuration = runtime === 'wazero'
				? {compile_policy: 'fresh uncached module per operation; verification outside timer'}
				: {flags: JSON.stringify(['--no-wasm-native-module-cache'])};
			expect(measuredTiming(copy, runtime, item.id, item.sha256, 'compile').status).toBe('ok');
		}
	});

	it('withholds mixed successful and failed launches rather than averaging them', () => {
		const copy = structuredClone(feature);
		const summary = copy.summaries.find(summary => summary.runtime === 'wasmtime' && summary.workload === item.id && summary.scenario === 'steady')!;
		summary.outcomes = { ok: 2, preflight_failed: 1 };
		expect(measuredTiming(copy, 'wasmtime', item.id, item.sha256, 'steady').status).toBe('failed');
		expect(measuredMemory(copy, 'wasmtime', item.id, item.sha256, 'steady', 'host.js_heap.end').status).toBe('failed');
	});

	it('does not publish zero-duration samples as valid latency', () => {
		const copy = structuredClone(feature);
		const summary = copy.summaries.find(summary => summary.runtime === 'wasmtime' && summary.workload === item.id && summary.scenario === 'steady')!;
		summary.median_ns_per_operation = 0;
		expect(measuredTiming(copy, 'wasmtime', item.id, item.sha256, 'steady')).toMatchObject({
			status: 'not-measured', reason: 'The operation completed below the timing clock resolution.'
		});
	});

	it('never substitutes heap for RSS or compile-only support for execution', () => {
		const memory = feature.memory.find(memory => memory.runtime === 'v8-optimizing-only' && memory.workload === item.id && memory.scenario === 'compile' && memory.metric === 'host.js_heap.end')!;
		const cell = measuredMemory(feature, 'v8-optimizing-only', item.id, item.sha256, 'compile', memory.metric);
		expect(cell.status).toBe('ok');
		if (cell.status === 'ok') expect(cell.value).toBe(memory.median_bytes);
		const incomplete = structuredClone(feature);
		incomplete.memory.find(value => value.runtime === memory.runtime && value.workload === memory.workload && value.scenario === memory.scenario && value.metric === memory.metric)!.independent_launches--;
		expect(measuredMemory(incomplete, 'v8-optimizing-only', item.id, item.sha256, 'compile', memory.metric).status).toBe('not-measured');
		expect(measuredMemory(feature, 'v8-optimizing-only', item.id, item.sha256, 'compile', 'invented.rss').status).toBe('not-measured');
		const async = feature.workloads.find(workload => workload.id === 'features/cm-async/future-stream-compile/1')!;
		expect(feature.runtimes.some(runtime => runtime.id === 'wasmtime-component-async')).toBe(false);
		expect(measuredTiming(feature, 'wasmtime-component-async', async.id, async.sha256, 'compile').status).toBe('not-collected');
	});

	it('keeps timing-only snapshots from inventing memory results',()=>{
		const latest=structuredClone(feature);
		latest.memory=[];latest.memorySource=undefined;
		expect(latest.memory).toHaveLength(0);
		expect(measuredMemory(latest,'wasmtime',item.id,item.sha256,'steady','process.peak_rss').status).toBe('not-collected');
	});

	it('checks projection bytes, metadata and hosted base paths', async () => {
		const bytes = JSON.stringify(feature);
		const digest = createHash('sha256').update(bytes).digest('hex');
		const entry:SnapshotEntry={id:feature.id,runId:feature.runId,created:feature.created,host:feature.host,projection:digest+'.summary.json',projectionSha256:digest,evidence:feature.evidence,evidenceSha256:feature.evidenceSha256};
		const fetcher = (async (path: string) => { expect(path).toBe('/wasm.fyi/wasmbench/' + entry.projection); return new Response(bytes); }) as typeof fetch;
		expect((await loadMeasuredSnapshot('/wasm.fyi/wasmbench/', entry, fetcher)).id).toBe(entry.id);
		await expect(loadMeasuredSnapshot('/wasm.fyi/wasmbench', entry, (async () => new Response(bytes + ' ')) as typeof fetch)).rejects.toThrow('checksum');
		await expect(loadMeasuredSnapshot('/wasm.fyi/wasmbench', { ...entry, host: { ...entry.host, hostname: 'wrong-host' } }, fetcher)).rejects.toThrow('metadata');
	});

	it('keeps historical host identity, fixed baselines and explicit gaps', () => {
        for (const arch of ['amd64','arm64']) {
            const report=structuredClone(feature);report.host={hostname:'fixture-'+arch,os:'linux',arch};
            const history:MeasuredWeeklyHistory={baseline:{report:report.id},results:[
                {targetWeek:'2026-10-03',revision:'d'.repeat(40),status:'measured',reports:[{runId:report.runId,collectedAt:report.created,reportSha256:report.sourceReportSha256}]},
                {targetWeek:'2026-09-26',revision:'e'.repeat(40),status:'not-collected'}
            ]};
            const cells=measuredHistory(history,[report],report.host,'wago',item.id,item.sha256,'steady');
            expect(cells).toHaveLength(2);
            expect(cells[0]).toMatchObject({role:'retrospective-revision',cell:{status:'ok',evidence:{report:report.id}}});
            expect(cells[1].cell.status).toBe('not-collected');
            const baseline=measuredHistory(history,[report],report.host,'wasmtime',item.id,item.sha256,'steady');
            expect(baseline[0]).toMatchObject({role:'fixed-comparison-baseline',cell:{status:'ok'}});
            expect(baseline[1].cell.status).toBe('not-collected');
            expect(measuredHistory(history,[],report.host,'wago',item.id,item.sha256,'steady')[0].cell.status).toBe('not-collected');
            expect(measuredHistory(history,[report],{...report.host,hostname:'other-host'},'wago',item.id,item.sha256,'steady')[0].cell.status).toBe('not-collected');
            expect(measuredHistory(history,[report],report.host,'wago',item.id,'0'.repeat(64),'steady')[0].cell.status).toBe('not-collected');
        }
    });
});

it('resolves historical corpus shards independently and rejects a changed receipt',()=>{
 const a=structuredClone(feature),b=structuredClone(feature);
 a.runId='history-a';a.id='history-a';b.runId='history-b';b.id='history-b';
 b.workloads[0].id='applications/second';
 for(const summary of b.summaries)summary.workload='applications/second';
 const history:MeasuredWeeklyHistory={baseline:{report:a.id,reports:[a.id,b.id]},results:[{targetWeek:'2026-10-03T23:59:00-04:00',revision:'d'.repeat(40),status:'measured',reports:[a,b].map(s=>({runId:s.runId,collectedAt:s.created,reportSha256:s.sourceReportSha256!}))}]};
 expect(measuredHistory(history,[a,b],a.host,'wago',item.id,item.sha256,'steady')[0].cell).toMatchObject({status:'ok',evidence:{report:a.id}});
 expect(measuredHistory(history,[a,b],a.host,'wago',b.workloads[0].id,item.sha256,'steady')[0].cell).toMatchObject({status:'ok',evidence:{report:b.id}});
 expect(measuredHistory(history,[a],a.host,'wago',b.workloads[0].id,item.sha256,'steady')[0].cell.status).toBe('not-collected');
 history.results[0].reports![1].reportSha256='changed';
 expect(()=>measuredHistory(history,[a,b],a.host,'wago',b.workloads[0].id,item.sha256,'steady')).toThrow('weekly manifest');
});

it('uses each engine’s pinned weekly report and keeps missing engine snapshots as gaps',()=>{
 const historical=structuredClone(feature);historical.id='weekly-wasmtime';historical.runId='weekly-wasmtime-run';
 historical.summaries.forEach(summary=>{summary.median_ns_per_operation=180;});
 const pin={revision:'e'.repeat(40),status:'measured',reports:[{runId:historical.runId,collectedAt:historical.created,reportSha256:historical.sourceReportSha256!}]};
 const history:MeasuredWeeklyHistory={baseline:{report:feature.id},results:[{targetWeek:'2026-10-03T23:59:00-04:00',revision:'d'.repeat(40),status:'measured',engines:{wasmtime:pin}}]};
 const point=measuredHistory(history,[feature,historical],feature.host,'wasmtime',item.id,item.sha256,'steady')[0];
 expect(point).toMatchObject({role:'retrospective-revision',revision:pin.revision,cell:{status:'ok',value:180,evidence:{report:historical.id}}});
 expect(measuredHistory(history,[feature,historical],feature.host,'wazero',item.id,item.sha256,'steady')[0].cell.status).toBe('not-collected');
 pin.reports[0].reportSha256='changed';
 expect(()=>measuredHistory(history,[feature,historical],feature.host,'wasmtime',item.id,item.sha256,'steady')).toThrow('weekly manifest');
});

it('selects the newest pinned call report independently of receipt order',()=>{
 const old=structuredClone(feature),precise=structuredClone(feature);
 precise.id='million-operation-call';precise.runId=precise.id;precise.created='2026-10-04T12:01:00Z';
 precise.summaries.forEach(row=>{row.median_ns_per_operation=9;});
 const receipts=[old,precise].map(s=>({runId:s.runId,collectedAt:s.created,reportSha256:s.sourceReportSha256}));
 const history:MeasuredWeeklyHistory={baseline:{report:old.id},results:[{targetWeek:'2026-10-03',revision:'a'.repeat(40),status:'measured',engines:{wasmtime:{revision:'a'.repeat(40),status:'measured',reports:receipts}}}]};
 expect(measuredHistory(history,[old,precise],old.host,'wasmtime',item.id,item.sha256,'steady')[0].cell).toMatchObject({status:'ok',value:9,evidence:{report:precise.id}});
 precise.summaries.forEach(row=>{row.outcomes={preflight_failed:3};row.median_ns_per_operation=null;});
 expect(measuredHistory(history,[old,precise],old.host,'wasmtime',item.id,item.sha256,'steady')[0].cell.status).toBe('failed');
});
