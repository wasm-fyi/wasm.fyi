import { describe, expect, it } from 'vitest';
import { aggregate, aggregateCohort } from './aggregates';
import { fmtU } from './format';
import { viewCell, viewData } from './view-data';
import { historyCell, historyChange, historySegments, historyCurve, historySeries, historyCallDetails, historyReusesEvidence, historyCohort, historyVersionChanges, historyComparison, historyCoverage, historyVerdict, historyEndpoints } from './history-values';
import { OTM_KEYS, historyPin } from './data/snapshot';
import { readFileSync } from 'node:fs';
import type { Scope } from './model';

const betaIndex=(machine:'m1'|'m2')=>viewData.history[machine].points.findIndex(p=>p.date==='2026-09-29');
const scope:Scope={machine:'m1',baseline:'A',hide:{},weighting:'workload'};
it('marks measured versions without inventing version changes around gaps',()=>{
 expect(historyVersionChanges(['not collected','v1','not collected','v1','v2','v3'],[NaN,1,NaN,2,3,NaN])).toEqual([1,4]);
 expect(historyVersionChanges(['v1','v2','v1'],[1,NaN,2])).toEqual([0]);
 expect(historyVersionChanges(['v1','v1','v2'],[NaN,NaN,NaN])).toEqual([]);
});
it('does not treat Wago source commits as release versions',()=>{
 const revision='0ef007c70581bf56155a4daf6fce8bda3f2c5ff1';
 expect(historyVersionChanges([revision,'v0.1.0-beta.11',revision,revision+'/source-digest'],[1,2,3,4])).toEqual([1]);
 for(const machine of ['m1','m2'] as const){
  const versions=viewData.history[machine].versions.G;
  const values=historySeries({...scope,machine},'G','exec')!;
  expect(historyVersionChanges(versions,values)).toEqual([betaIndex(machine)]);
 }
});
it('curves between recorded endpoints with bounded horizontal tangents',()=>{
 expect(historyCurve('0,10 20,0 40,5')).toBe('M 0,10 C 10,10 10,0 20,0 C 30,0 30,5 40,5');
 expect(historyCurve('20,5')).toBe('M 20,5');
 expect(historyCurve('')).toBe('');
});
it('connects recorded chart points across empty dates without creating measurements',()=>{
 const values=[Number.NaN,2,Number.NaN,4,Number.NaN];
 expect(historySegments(values,i=>i*10,v=>v,true)).toEqual(['10.0,2.0 30.0,4.0']);
 expect(Number.isNaN(values[2])).toBe(true);
 expect(historySegments([Number.NaN],i=>i,v=>v,true)).toEqual([]);
});
describe('recorded weekly history',()=>{
	it('aligns host dates and keeps actual revisions and collection dates',()=>{
        const dates=viewData.history.m1.points.map(p=>p.date);
        expect(dates).toEqual([...dates].sort());
        expect(viewData.history.m2.points.map(p=>p.date)).toEqual(dates);
        for(const machine of ['m1','m2'] as const){
            const beta=betaIndex(machine);expect(beta).toBeGreaterThanOrEqual(0);
            expect(viewData.history[machine].points[beta].revision).toBe('9f01d145d54ac7ab458b6b2f6047db90a757410a');
            expect(viewData.history[machine].versions.G[beta]).toBe('v0.1.0-beta.11');
            for(const p of viewData.history[machine].points)if(p.collectedAt)expect(Date.parse(p.collectedAt)).toBeGreaterThan(Date.parse(p.date+'T00:00:00Z'));
        }
        for(const [machine,name] of [['m1','history-hub'],['m2','history']] as const){
            const raw=JSON.parse(readFileSync(new URL(`../../data/${name}/weekly.json`,import.meta.url),'utf8'));
            for(const [i,point] of viewData.history[machine].points.entries()){
                const source=raw.results.find((p:{targetWeek:string})=>new Date(p.targetWeek).toLocaleDateString('en-CA',{timeZone:'America/New_York'})===point.date);
                expect(point.status).toBe(point.releases?'measured':source?.status??'not-collected');
                if(!source && !point.currentLatency?.G)expect(historyCell(machine,'applications/image-blur','G','steady',i).report).toBe('');
            }
        }
    });
    it('uses the same verified beta.11 cells in current and release history',()=>{
        for(const machine of ['m1','m2'] as const)for(const workload of viewData.catalogue)
            for(const metric of ['compile','inst','first','steady'] as const){
                const current=viewCell(machine,'s1',workload.id,'G',metric);
                const historical=historyCell(machine,workload.id,'G',metric,betaIndex(machine));
                if(current.report && !workload.id.startsWith('features/')){
                    expect(historical.report).toBe(current.report);
                    expect(historical.st).toBe(current.st);
                    expect(historical.v).toBe(current.v);
                }
                if(historical.report)expect(viewData.reports[historical.report]).toBeDefined();
            }
    });
    it('retains exact source-pinned beta.11 timing values in the canonical release capture',()=>{
        const reports=new Map<string,ReturnType<typeof JSON.parse>>();
        for(const machine of ['m1','m2'] as const)for(const workload of viewData.catalogue)
            for(const [metric,scenario] of [['compile','compile'],['inst','instantiate'],['first','first-call'],['steady','steady']] as const){
                const historical=historyCell(machine,workload.id,'G',metric,betaIndex(machine));
                if(historical.st!=='ok')continue;
                if(!reports.has(historical.report))reports.set(historical.report,JSON.parse(readFileSync(new URL(`../../data/${viewData.reports[historical.report].evidence.includes('/')?viewData.reports[historical.report].evidence:'wasmbench/'+viewData.reports[historical.report].evidence}`,import.meta.url),'utf8')));
                const report=reports.get(historical.report)!;
                const summary=report.summaries.find((s:{runtime:string;workload:string;scenario:string;profile:string})=>s.runtime==='wago'&&s.workload===workload.id&&s.scenario===scenario&&s.profile==='timing');
                expect(summary).toBeDefined();
                expect(historical.v).toBe(summary.median_ns_per_operation/1e6);
                expect(report.runtimes.find((r:{id:string})=>r.id==='wago').description.runtime_version).toMatch(/^9f01d145d54ac7ab458b6b2f6047db90a757410a\//);
            }
    });
    it('does not reuse erased comparison-engine measurements',()=>{
        for(const machine of ['m1','m2'] as const)for(const cid of ['A','D'] as const){
            expect(historyCell(machine,'applications/image-blur',cid,'steady',betaIndex(machine)).st).toBe('nm');
            const series=historySeries({...scope,machine},cid,'exec');
            expect(series == null || Number.isNaN(series[betaIndex(machine)])).toBe(true);
        }
    });
	it('retains a failed historical contract as a gap instead of interpolating it',()=>{
		const entry=Object.entries(viewData.history.m1.cells).find(([key,cells])=>key.endsWith('|G|steady') && cells.some(c=>c.st==='failed'))!;
		const workload=entry[0].slice(0,-'|G|steady'.length);
		const values=historySeries(scope,'G','exec',workload);
		const failed=entry[1].findIndex(c=>c.st==='failed');
		expect(values==null || Number.isNaN(values[failed])).toBe(true);
		expect(historyCell('m1',workload,'G','steady',failed).st).toBe('failed');
		expect(historySegments([1,2,Number.NaN,4],i=>i,v=>v)).toEqual(['0.0,1.0 1.0,2.0','3.0,4.0']);
	});
	it('cannot fabricate history for a feature-only workload or uncollected backend',()=>{
		expect(historySeries(scope,'A','exec','features/simd/i32x4-add/64')).toBeNull();
		expect(historySeries(scope,'C','exec')).toBeNull();
		expect(historyChange({st:'failed',report:''},{st:'ok',v:1,report:'other'})).toBeNull();
	});
});


it('offers measured paths and a distinct legacy callback history without a summed metric',()=>{
 expect(OTM_KEYS).toContain('callTotal');expect(OTM_KEYS).not.toContain('wasmHostLoop');expect(OTM_KEYS).not.toContain('hostWasm');expect(OTM_KEYS).not.toContain('wasmHost');expect(OTM_KEYS).not.toContain('roundTrip');
 expect(historyCallDetails({...scope,baseline:'G'},'G',betaIndex('m1'))).toContain('Wasm → host → Wasm');
 expect(historyCallDetails({...scope,baseline:'G'},'G',betaIndex('m1'))).toContain('Host → Wasm → host');
 expect(historyCallDetails({...scope,baseline:'G'},'G',betaIndex('m1'))).toContain('guest loop');
});
it('retains a newly recorded engine point without filling its older gap',()=>{
 const h=viewData.history.m1,last=h.points.length-1,beta=betaIndex('m1');
 const workload=h.workloads.find(w=>!w.startsWith('features/')&&historyCell('m1',w,'G','steady',last).st==='ok'&&historyCell('m1',w,'G','steady',beta).st==='ok')!;
 const prior=h.cells,priorPoints=h.points;
 try {
  h.cells={...prior};
  h.points=priorPoints.map(p=>({...p,currentLatency:p.currentLatency?Object.fromEntries(Object.entries(p.currentLatency).filter(([cid])=>cid!=='A')):undefined}));
  for(const key of Object.keys(h.cells))if(key.endsWith('|A|steady'))h.cells[key]=h.points.map(()=>({st:'nm',report:'',role:'retrospective-revision'}));
  h.cells[`${workload}|A|steady`][last]={...historyCell('m1',workload,'G','steady',last),role:'retrospective-revision'};
  const values=historySeries({...scope,baseline:'G',hide:Object.fromEntries(viewData.applicationConfigurations.filter(c=>c!=='G'&&c!=='A').map(c=>[c,true]))},'A','exec');
  expect(values).not.toBeNull();expect(values!.slice(0,last).every(Number.isNaN)).toBe(true);expect(values![last]).toBeGreaterThan(0);
  expect(historySeries({...scope,baseline:'G'},'A','cov')![0]).toBeNaN();
 } finally {h.cells=prior;h.points=priorPoints;}
});

it('identifies reused WAVM evidence without treating equal version labels as proof',()=>{
 const h=viewData.history.m2,a=h.points.findIndex(p=>p.date==='2026-09-26'),b=h.points.findIndex(p=>p.date==='2026-10-03');
 if(a>=0){expect(historyReusesEvidence('m2','L','hostWasm',a,b)).toBe(true);expect(historyReusesEvidence('m2','G','hostWasm',a,b)).toBe(false);}
 expect(historyReusesEvidence('m2','L','hostWasm',b,b)).toBe(false);
});

it('anchors relative history to each machine first measured point while retaining its earlier gaps',()=>{
 for(const machine of ['m1','m2'] as const){
  const h=viewData.history[machine],i=historyPin(machine);
  expect(h.points[i].status).toBe('measured');
  expect(h.points.slice(0,i).every(p=>p.status!=='measured')).toBe(true);
 }
 const h=viewData.history.m1,original=h.points;
 try{
  const measured=original[historyPin('m1')];
  h.points=[{...measured,date:'2025-10-04',status:'not-collected'},{...measured,date:'2025-10-11'},{...measured,date:'2025-10-18'}];
  expect(historyPin('m1')).toBe(1);
  h.points.unshift({...measured,date:'2025-09-27'});
  expect(historyPin('m1')).toBe(0);
  expect(h.points[historyPin('m1')].date).toBe('2025-09-27');
 }finally{h.points=original;}
});


it('does not let an older failure change a later historical average',()=>{
 const selected:Scope={machine:'m2',baseline:'G',hide:{},weighting:'corpus'};
 const h=viewData.history.m2,beta=betaIndex('m2');
 const before=historySeries(selected,'G','exec')![beta];
 const older=h.points.findIndex((p,i)=>i<beta && p.status==='measured' && h.workloads.some(w=>historyCell('m2',w,'G','steady',i).st==='ok'));
 const workload=h.workloads.find(w=>historyCell('m2',w,'G','steady',older).st==='ok'&&historyCell('m2',w,'G','steady',beta).st==='ok')!;
 const cells=h.cells[`${workload}|G|steady`],original=cells[older];
 try{cells[older]={st:'failed',report:original.report,role:original.role};expect(historySeries(selected,'G','exec')![beta]).toBe(before);}finally{cells[older]=original;}
});
it('does not let another historical engine change Wago workload selection or its average',()=>{
 const selected:Scope={machine:'m2',baseline:'A',hide:{},weighting:'corpus'};
 const h=viewData.history.m2,i=h.points.findIndex(p=>p.date==='2026-10-03');
 const before=historySeries(selected,'G','exec')![i],cohort=historyCohort(selected,'G','exec',i);
 const cells=h.cells[`${cohort[0]}|A|steady`],original=cells[i];
 try{
  cells[i]={st:'failed',report:original.report,role:original.role};
  expect(historySeries(selected,'G','exec')![i]).toBe(before);
  expect(historyCohort(selected,'G','exec',i)).toEqual(cohort);
 }finally{cells[i]=original;}
 expect(cohort).toEqual(historyCohort(selected,'G','exec',betaIndex('m2')));
});
it('identifies Wasmer partial WASI coverage and compares release/main on identical recorded workloads',()=>{
 for(const machine of ['m1','m2'] as const){
  // Keep the six-engine cohort for this WASI coverage regression: the C AOT
  // engines do not execute WASI and would exclude those contracts entirely.
  const selected:Scope={...scope,machine,hide:{...scope.hide,T:true,U:true},weighting:'corpus'},h=viewData.history[machine];
  const a=h.points.findIndex(p=>p.date==='2026-10-01'),b=h.points.findIndex(p=>p.date==='2026-10-03');
  expect(historyCoverage(selected,'D','exec',a).complete).toBe(true);
  const coverage=historyCoverage(selected,'D','exec',b);expect(coverage.complete).toBe(false);
  expect(coverage.measured).toBeLessThan(coverage.reference);
  const comparison=historyComparison(selected,'D','exec',a,b)!;
  expect(comparison.count).toBe(coverage.measured);
  const cells=historyCohort(selected,'D','exec',b).map(w=>({w: viewData.catalogue.find(item=>item.id===w)!,a:historyCell(machine,w,'D','steady',a).v!,b:historyCell(machine,w,'D','steady',b).v!}));
  const groups=[...new Set(cells.map(c=>c.w.group))];
  const mean=(key:'a'|'b')=>Math.exp(groups.reduce((sum,g)=>{const xs=cells.filter(c=>c.w.group===g);return sum+xs.reduce((total,c)=>total+Math.log(c[key]),0)/xs.length;},0)/groups.length);
  expect(comparison.before).toBeCloseTo(mean('a'),10);expect(comparison.after).toBeCloseTo(mean('b'),10);
  expect(comparison.ratio).toBeCloseTo(mean('b')/mean('a'),12);
  expect(comparison.before).not.toBe(historySeries(selected,'D','exec')![a]);
 }
});
it('uses current reference cohorts for every engine and every aggregate metric',()=>{
 for(const machine of ['m1','m2'] as const)for(const [key,metric,group,col] of [['exec','steady','lat',3],['compile','compile','lat',0],['inst','inst','lat',1],['mem','rss','mem',2]] as const){
  const selected:Scope={...scope,machine};
  for(const cid of viewData.applicationConfigurations){
   const reference=aggregateCohort(selected,group,cid,col).cohort;if(!reference.length)continue;
   const h=viewData.history[machine];
   for(const [i] of h.points.entries()){
    const expected=reference.filter(w=>{const c=historyCell(machine,w.id,cid,metric,i);return !!c.report&&c.st==='ok'&&c.v!=null&&Number.isFinite(c.v)&&c.v>0;}).map(w=>w.id);
    expect(historyCohort(selected,cid,key,i)).toEqual(expected);
    expect(historyCoverage(selected,cid,key,i).complete).toBe(expected.length===reference.length);
   }
  }
 }
});

it('recalculates every sealed week on the current reference cohort, preserving missing measurements',()=>{
 let checked=0;
 for(const machine of ['m1','m2'] as const)for(const weighting of ['corpus','workload'] as const){
  const selected:Scope={machine,baseline:'G',hide:{},weighting};
  const h=viewData.history[machine];
  for(const [key,metric] of [['compile','compile'],['inst','inst'],['exec','steady']] as const){
   const series=new Map(viewData.applicationConfigurations.map(cid=>[cid,historySeries(selected,cid,key)]));
   for(const [i,point] of h.points.entries()){
    if(point.status!=='measured'||point.currentLatency)continue;
    const workloads=aggregateCohort({...selected,snapshot:'s1'},'lat','G',key==='exec'?3:key==='compile'?0:1).cohort;
    const ok=(id:string,cid:typeof viewData.applicationConfigurations[number])=>{const c=historyCell(machine,id,cid,metric,i);return !!c.report&&c.st==='ok'&&c.v!=null&&Number.isFinite(c.v)&&c.v>0;};
    for(const cid of viewData.applicationConfigurations){
     const cohort=workloads.filter(w=>ok(w.id,cid));
     const value=series.get(cid)?.[i];
     if(!cohort.length){expect(value==null||Number.isNaN(value)).toBe(true);continue;}
     const groups=[...new Set(cohort.map(w=>w.group))];
     const logs=cohort.map(w=>Math.log(historyCell(machine,w.id,cid,metric,i).v!));
     const expected=weighting==='workload'?Math.exp(logs.reduce((a,b)=>a+b,0)/logs.length):Math.exp(groups.reduce((sum,g)=>{const indices=cohort.flatMap((w,j)=>w.group===g?[j]:[]);return sum+indices.reduce((a,j)=>a+logs[j],0)/indices.length;},0)/groups.length);
     expect(value).toBeCloseTo(expected,10);
     expect(historyCohort(selected,cid,key,i)).toEqual(cohort.map(w=>w.id));checked++;
    }
   }
  }
 }
 expect(checked).toBeGreaterThan(100);
});


for(const machine of ['m1','m2'] as const)for(const weighting of ['corpus','workload'] as const)
it(`matches current and beta.11 history averages exactly on ${machine} with ${weighting} weighting`,()=>{
 for(const hide of [{},{A:true,D:true}])for(const baseline of ['A','G'] as const){
  const selected:Scope={machine,weighting,hide,baseline};
  const beta=betaIndex(machine);
  expect(viewData.history[machine].points[beta].currentLatency?.G).toBe('s1');
  for(const [key,col] of [['compile',0],['inst',1],['exec',3]] as const){
   const current=aggregate(selected,'lat','G',col)!;
   const historical=historySeries(selected,'G',key)![beta];
   expect(historical).toBe(current.v);
   expect(fmtU(historical,'ms')).toBe(fmtU(current.v,'ms'));
   expect(historyCohort(selected,'G',key,beta)).toHaveLength(current.count);
  }
 }
});

it('shows all captured engine releases at publication dates using their exact current evidence',()=>{
 const releases=[['A','46.0.1','2026-06-24'],['D','7.5.0','2026-10-01'],['E','1.12.0','2026-05-29'],['F','14.6.202.34-node.21','2026-06-24'],['L','nightly-2026-04-05-4e82bb9','2026-04-05']] as const;
 for(const machine of ['m1','m2'] as const)for(const [cid,version,date] of releases){
  const h=viewData.history[machine],i=h.points.findIndex(p=>p.date===date);
  expect(i).toBeGreaterThanOrEqual(0);expect(h.versions[cid][i]).toBe(version);
  expect(h.points[i].releases?.[cid]?.version).toBe(version);
  const selected:Scope={...scope,machine};
  for(const [key,metric,col] of [['compile','compile',0],['inst','inst',1],['exec','steady',3]] as const){
   expect(historySeries(selected,cid,key)![i]).toBe(aggregate(selected,'lat',cid,col)!.v);
   for(const w of viewData.catalogue.filter(w=>!w.id.startsWith('features/'))){
    const current=viewCell(machine,'s1',w.id,cid,metric);if(!current.report)continue;
    const captured=historyCell(machine,w.id,cid,metric,i);
    expect(captured.report).toBe(current.report);expect(captured.v).toBe(current.v);expect(captured.st).toBe(current.st);
   }
  }
 }
});

describe('change report verdicts',()=>{
 it('uses the point estimate when a capture has no interval',()=>{
  expect(historyVerdict({delta:.1,fixed:false})).toEqual({verdict:'regressed',estimate:true});
  expect(historyVerdict({delta:-.1,fixed:false})).toEqual({verdict:'improved',estimate:true});
  expect(historyVerdict({delta:.01,fixed:false})).toEqual({verdict:'no practical change',estimate:true});
 });
 it('requires the whole interval to clear the threshold',()=>{
  expect(historyVerdict({delta:.1,interval:[.05,.15],fixed:false}).verdict).toBe('regressed');
  expect(historyVerdict({delta:.1,interval:[-.01,.15],fixed:false}).verdict).toBe('inconclusive');
  expect(historyVerdict({delta:0,interval:[0,0],fixed:true}).verdict).toBe('reused evidence');
 });
 it('snaps report endpoints to measured points inside the range',()=>{
  expect(historyEndpoints([NaN,NaN,1,NaN,2,NaN],0,5)).toEqual([2,4]);
  expect(historyEndpoints([NaN,1,NaN],0,2)).toBeNull();
  expect(historyEndpoints(null,0,2)).toBeNull();
 });
 it('reports real verdicts for every machine over its full range',()=>{
  for(const machine of ['m1','m2'] as const){
   const s:Scope={...scope,machine};
   const series=historySeries(s,'A','exec');
   const ends=historyEndpoints(series,0,series!.length-1)!;
   expect(ends).not.toBeNull();
   const after=new Set(historyCohort(s,'A','exec',ends[1]));
   const verdicts=historyCohort(s,'A','exec',ends[0]).filter(w=>after.has(w)).map(w=>historyChange(historyCell(machine,w,'A','steady',ends[0]),historyCell(machine,w,'A','steady',ends[1]))).filter(c=>c!=null).map(c=>historyVerdict(c!).verdict);
   expect(verdicts.length).toBeGreaterThan(0);
   expect(new Set(verdicts).size).toBeGreaterThan(1);
  }
 });
});
