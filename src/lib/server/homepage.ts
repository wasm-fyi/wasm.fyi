import {bakePageSeed} from '$lib/api/controller.svelte';
import {CFG} from '$lib/data/runtimes';
import {absOf,combinedLatency,compileExcluded,isVisible,totalWorkloads} from '$lib/model';
import {ui} from '$lib/state.svelte';
import {viewCell,viewData} from '$lib/view-data';
import {CALL_PATHS} from '$lib/call-paths';
import {summarizeFeatures} from '$lib/feature-summary';
import {runtimeFilterRows} from '$lib/runtime-filter-data';
import {HOME_METRICS,type HomeMetric,type Homepage,type HomeMachine} from '$lib/homepage';
export async function bakeHomepage(origin:string):Promise<Homepage>{
 const out:Homepage={schema:1,revision:'',samples:{all:0,latest:0},machines:{}};
 for(const machine of ['m1','m2','m3'] as const){
  // Use the benchmarks seed directly so the homepage ranks engines using the
  // exact same 100%-passing compiler cohort and geometric-mean aggregates as /benchmarks.
  const seed=await bakePageSeed(origin,'/benchmarks/',machine);if(seed.machine!==machine)continue;
  const complete=new Set(runtimeFilterRows(viewData,machine,CFG,false,'geo').filter(r=>r.values.pass===100).map(r=>r.id));
  const scope=ui.scope;
  const metrics={} as HomeMachine['metrics'];
  for(const metric of Object.keys(HOME_METRICS) as HomeMetric[]){
   const rows=CFG.filter(c=>viewData.applicationConfigurations.includes(c.id)&&complete.has(c.id)&&isVisible(scope,c)).map(c=>{
    const v=metric==='e2e'?combinedLatency(scope,c,[0,1,2,3])?.total:metric==='calls'?(()=>{const cells=CALL_PATHS.map(p=>viewCell(machine,ui.snap,p.id,c.id,'steady'));return cells.every(x=>x.st==='ok'&&x.v!=null&&x.v>0)?cells.reduce((sum,x)=>sum+x.v!,0):null})():metric==='compile'&&compileExcluded(scope,c,'compile')?null:absOf(scope,HOME_METRICS[metric].group,c.id,metric==='compile'?0:metric==='inst'?1:3)?.v;
    return {c:{id:c.id,rt:c.rt,be:c.be,col:c.col,hollow:c.hollow,pattern:c.pattern},v};
   }).filter((r):r is {c:typeof r.c;v:number}=>r.v!=null&&Number.isFinite(r.v)&&r.v>0).sort((a,b)=>a.v-b.v);
   metrics[metric]={total:rows.length,rows:rows.slice(0,10).map(r=>({...r,bar:rows[0].v/r.v*100}))};
  }
  const updated=Object.values(viewData.reports).map(r=>r.created.slice(0,10)).sort().at(-1)??null;
  const host=viewData.hosts[machine].label,workloads=totalWorkloads();
  out.revision=seed.summary.revision;out.samples={all:viewData.statistics.allTimingSamples??0,latest:viewData.statistics.timingSamples??0};
  const featureSeed=await bakePageSeed(origin,'/features/',machine);
  out.machines[machine]={host,updated,workloads,metrics,features:featureSeed.machine===machine?summarizeFeatures(ui.scope):null};
 }
 ui.machine='m1';
 return out;
}
