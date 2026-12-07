import {CALL_LOOP_WORKLOAD,CALL_LOOP_ITERATIONS,CALL_MIN_BATCH_NS} from './call-paths';
/** Measured-data boundary. View slots and preview names are never runtime identities. */
export interface MeasuredHost { hostname: string; os: string; arch: string }
export interface SnapshotEntry {
	id: string; runId: string; created: string; host: MeasuredHost;
	projection: string; projectionSha256: string; evidence: string; evidenceSha256: string;
}
export interface MeasuredRuntime {
	id: string;
	description: { runtime: string; runtime_version: string; backend: string; [key: string]: unknown };
	file_sha256: Record<string, string>;
}
export interface MeasuredWorkload {
	id: string; sha256: string; work_unit: string; units_per_invocation: number;
	provenance?: { scope?: string; baseline?: boolean; [key: string]: unknown };
}
export interface TimingSummary {
	runtime: string; workload: string; scenario: string; profile: string;
	outcomes: Record<string, number>; latency_status: string;
	median_ns_per_operation: number | null; min_batch_elapsed_ns?:number; ci95_low?: number | null; ci95_high?: number | null;
	independent_launches: number; sample_count: number;
}
export interface MeasuredSnapshot {
	id: string; runId: string; created: string; host: MeasuredHost;
	sourceReportSha256: string;
	options: { launches: number };
	evidence: string; evidenceSha256: string;
	memorySource?: {id:string;note:string}; codeSource?: {id:string;note:string};
	runtimes: MeasuredRuntime[]; workloads: MeasuredWorkload[]; summaries: TimingSummary[];
	memory: { runtime: string; workload: string; scenario: string; metric: string; median_bytes: number; ci95_low_bytes?: number; ci95_high_bytes?: number; independent_launches: number }[];
	codeRecords: { runtime: string; workload: string; status: string; image_bytes?: number; [key: string]: unknown }[];
}

export interface HistoricalEnginePoint {
	revision: string; version?: string; collectedAt?: string; status: string; runId?: string; reportSha256?: string;
	reports?: {runId:string;collectedAt:string;reportSha256:string}[];
}
export interface MeasuredWeeklyHistory {
	baseline: { report: string; reports?: string[] };
	results: (HistoricalEnginePoint & {targetWeek:string; engines?:Record<string,HistoricalEnginePoint>})[];
}

export function historicalRuntimePoint(week:MeasuredWeeklyHistory['results'][number],runtime:string) {
	return week.engines ? week.engines[runtime] ?? null : runtime === 'wago' ? week : null;
}

/** Exact per-engine weekly pins and explicitly fixed legacy baselines; no interpolation. */
export function measuredHistory(history: MeasuredWeeklyHistory, snapshots: MeasuredSnapshot[], host: MeasuredHost, runtime: string, workload: string, artifactSha256: string, scenario: string) {
	const matches=(snapshot:MeasuredSnapshot)=>snapshot.workloads.some(w=>w.id===workload&&w.sha256===artifactSha256)&&snapshot.runtimes.some(r=>r.id===runtime)&&snapshot.summaries.some(s=>s.runtime===runtime&&s.workload===workload&&s.scenario===scenario&&s.profile==='timing');
	const baseline = snapshots.find(snapshot => (history.baseline.reports||[history.baseline.report]).includes(snapshot.id)&&matches(snapshot));
	return history.results.map(week => {
		const pin=historicalRuntimePoint(week,runtime), retrospective=!!pin || !!week.engines || runtime==='wago';
		const role = retrospective ? 'retrospective-revision' as const : 'fixed-comparison-baseline' as const;
		const receipts=pin?.reports || (pin?[pin]:[]);
		const receiptRuns=new Set(receipts.map(receipt=>receipt.runId));
		const snapshot = retrospective ? snapshots.filter(snapshot=>receiptRuns.has(snapshot.runId)&&matches(snapshot)).sort((a,b)=>b.created.localeCompare(a.created))[0] : baseline;
		const receipt=receipts.find(receipt=>receipt.runId===snapshot?.runId);
		let cell: MeasuredCell;
		if (week.status !== 'measured' || pin && pin.status !== 'measured' || !snapshot) cell = { status: 'not-collected', reason: 'This historical point was not collected.' };
		else if (measuredHostKey(snapshot.host) !== measuredHostKey(host)) cell = { status: 'not-collected', reason: 'This historical report belongs to a different host.' };
		else {
			if (retrospective && (snapshot.created !== receipt?.collectedAt || snapshot.sourceReportSha256 !== receipt?.reportSha256)) throw new Error('Historical report differs from its weekly manifest');
			cell = measuredTiming(snapshot, runtime, workload, artifactSha256, scenario);
		}
		return { targetWeek: week.targetWeek, revision: pin?.revision, role, cell };
	});
}
export interface EvidenceReference { report: string; runId: string; collectedAt: string; evidence: string; sha256: string }
export type MeasuredCell =
	| { status: 'ok'; value: number; unit: 'ns/invocation' | 'ns/cycle' | 'bytes'; interval?: [number, number]; evidence: EvidenceReference }
	| { status: 'unsupported' | 'failed' | 'not-measured' | 'not-collected' | 'not-applicable'; reason: string; evidence?: EvidenceReference };

export const measuredHostKey = (host: MeasuredHost) => JSON.stringify([host.hostname, host.os, host.arch]);
const finite = (value: unknown): value is number => typeof value === 'number' && Number.isFinite(value) && value >= 0;
const reference = (snapshot: MeasuredSnapshot): EvidenceReference => ({ report: snapshot.id, runId: snapshot.runId, collectedAt: snapshot.created, evidence: snapshot.evidence, sha256: snapshot.evidenceSha256 });
const interval = (low: unknown, high: unknown): [number, number] | undefined => {
	if (low == null && high == null) return undefined;
	if (!finite(low) || !finite(high) || low > high) throw new Error('Invalid measured interval');
	return [low, high];
};

function contract(snapshot: MeasuredSnapshot, runtime: string, workload: string, artifactSha256: string): MeasuredCell | undefined {
	if (!snapshot.runtimes.some(config => config.id === runtime)) return { status: 'not-collected', reason: 'This pinned configuration was not collected in this report.' };
	const item = snapshot.workloads.find(item => item.id === workload);
	if (!item) return { status: 'not-collected', reason: 'This exact workload contract was not collected in this report.' };
	if (item.sha256 !== artifactSha256) return { status: 'not-collected', reason: 'The measured artifact differs from the requested artifact.' };
	return undefined;
}

function outcome(snapshot: MeasuredSnapshot, runtime: string, workload: string, scenario: string): MeasuredCell | undefined {
	const summary = snapshot.summaries.find(item => item.runtime === runtime && item.workload === workload && item.scenario === scenario && item.profile === 'timing');
	if (!summary) return { status: 'not-measured', reason: 'No timing outcome was collected for this scenario.', evidence: reference(snapshot) };
	if (Object.entries(summary.outcomes).some(([status, count]) => count > 0 && status !== 'ok' && status !== 'unsupported')) {
		return { status: 'failed', reason: 'At least one launch failed; no performance credit is assigned.', evidence: reference(snapshot) };
	}
	if (!(summary.outcomes.ok > 0)) return { status: summary.outcomes.unsupported > 0 ? 'unsupported' : 'not-measured', reason: 'No successful launch was recorded.', evidence: reference(snapshot) };
	return undefined;
}

/** Nanoseconds per measured invocation. Guest-operation throughput needs workload.units_per_invocation. */
export function measuredTiming(snapshot: MeasuredSnapshot, runtime: string, workload: string, artifactSha256: string, scenario: string): MeasuredCell {
	const missing = contract(snapshot, runtime, workload, artifactSha256) ?? outcome(snapshot, runtime, workload, scenario);
	if (missing) return missing;
	if (scenario === 'compile' && (runtime === 'wazero' || runtime.startsWith('v8-'))) {
		const description = snapshot.runtimes.find(item => item.id === runtime)!.description;
		const configuration = description.effective_configuration as Record<string, unknown> | undefined;
		const audited = runtime === 'wazero'
			? typeof configuration?.compile_policy === 'string' && configuration.compile_policy.startsWith('fresh uncached module per operation;')
			: typeof configuration?.flags === 'string' && (JSON.parse(configuration.flags) as string[]).includes('--no-wasm-native-module-cache');
		if (!audited) return {status: 'not-measured', reason: 'This report predates the uncached compile policy; recollection is required.', evidence: reference(snapshot)};
	}
	const summary = snapshot.summaries.find(item => item.runtime === runtime && item.workload === workload && item.scenario === scenario && item.profile === 'timing')!;
	if (!finite(summary.median_ns_per_operation) || summary.latency_status === 'failed_cell' || summary.sample_count <= 0 || summary.independent_launches <= 0) throw new Error('Successful timing lacks valid measured samples');
	if (summary.median_ns_per_operation <= 0) return {status: 'not-measured', reason: 'The operation completed below the timing clock resolution.', evidence: reference(snapshot)};
	const loop=workload===CALL_LOOP_WORKLOAD && ['steady','first-call'].includes(scenario);
 const units=loop?CALL_LOOP_ITERATIONS:1;
 if(loop){
  const contract=snapshot.workloads.find(w=>w.id===workload)!;
  if(contract.units_per_invocation!==units || contract.work_unit!=='wasm-host-wasm_cycle')throw Error('Callback-loop count differs from its recorded work units');
  if(scenario==='steady' && (summary.min_batch_elapsed_ns==null || summary.min_batch_elapsed_ns<CALL_MIN_BATCH_NS))return {status:'not-measured',reason:'Callback-loop batches must contain at least 0.5 ms of timed work.',evidence:reference(snapshot)};
 }
 const bounds=interval(summary.ci95_low,summary.ci95_high);
 return { status:'ok', value:summary.median_ns_per_operation/units, unit:loop?'ns/cycle':'ns/invocation', interval:bounds?.map(v=>v/units) as [number,number]|undefined, evidence:reference(snapshot) };
}

/** Exact observer and scenario only: heap, RSS, PSS, totals and deltas are different metrics. */
export function measuredMemory(snapshot: MeasuredSnapshot, runtime: string, workload: string, artifactSha256: string, scenario: string, metric: string): MeasuredCell {
	const missing = contract(snapshot, runtime, workload, artifactSha256) ?? outcome(snapshot, runtime, workload, scenario);
	if (missing) return missing;
	if (!snapshot.memorySource) return { status: 'not-collected', reason: 'This report contains no memory-profile pass.', evidence: reference(snapshot) };
	const measurement = snapshot.memory.find(item => item.runtime === runtime && item.workload === workload && item.scenario === scenario && item.metric === metric);
	if (!measurement) return { status: 'not-measured', reason: 'This exact memory observer and boundary were not measured.', evidence: reference(snapshot) };
	if (measurement.independent_launches !== snapshot.options.launches) return { status: 'not-measured', reason: 'The memory observer has incomplete independent-launch coverage.', evidence: reference(snapshot) };
	if (!finite(measurement.median_bytes)) throw new Error('Invalid measured memory');
	return { status: 'ok', value: measurement.median_bytes, unit: 'bytes', interval: interval(measurement.ci95_low_bytes, measurement.ci95_high_bytes), evidence: reference(snapshot) };
}

/** Fetch the compact projection and check its bytes and metadata against the published index. */
export async function loadMeasuredSnapshot(basePath: string, entry: SnapshotEntry, fetcher: typeof fetch = fetch): Promise<MeasuredSnapshot> {
	if (!/^[a-f0-9]{64}\.summary\.json$/.test(entry.projection) || !/^[a-f0-9]{64}$/.test(entry.projectionSha256)) throw new Error('Invalid snapshot projection reference');
	const response = await fetcher(basePath.replace(/\/+$/, '') + '/' + entry.projection);
	if (!response.ok) throw new Error('Snapshot request failed: ' + response.status);
	const bytes = await response.arrayBuffer();
	const digest = [...new Uint8Array(await crypto.subtle.digest('SHA-256', bytes))].map(byte => byte.toString(16).padStart(2, '0')).join('');
	if (digest !== entry.projectionSha256) throw new Error('Snapshot projection checksum mismatch');
	const snapshot = JSON.parse(new TextDecoder().decode(bytes)) as MeasuredSnapshot;
	if (snapshot.id !== entry.id || snapshot.runId !== entry.runId || snapshot.created !== entry.created || snapshot.evidence !== entry.evidence || snapshot.evidenceSha256 !== entry.evidenceSha256 || measuredHostKey(snapshot.host) !== measuredHostKey(entry.host)) throw new Error('Snapshot metadata differs from its index');
	return snapshot;
}
