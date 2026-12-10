import {isLocalComparison} from '../local-comparison';
import {base} from '$app/paths';
import {decodeBakedSeed} from './baked-codec';
import {comparisonBaseline} from '../comparison-baseline';
import {localDate} from './calendar-date';
import {CompactClient} from './compact-client';
import {apiHistory,historyKey,type Timeline} from './history.svelte';
import {carryLatestAvailable,historyFactor,scaledChange,type HistoricalSummary,type HistoricalComparison,type HistoricalReport} from './compact-history';
import {unpackMatrixAsync,type CompactMatrix,type ScalarResult,type CompactAggregate} from './compact-matrix';
import {computationCheckpoint} from '../computation';
import {datasetView,emptyView,viewData} from './view.svelte';
import {ui} from '../state.svelte';
import {CFG,CB,WF,sortCFG,registerConfiguration} from '../data/runtimes';
import {legacySlots} from './catalog';
import {engineMarker} from '../data/engine-marker';
import type {CfgId,MachineId,MetricKey,OtMetricKey,Cfg,Bench} from '../data/types';
import type {Scope} from '../model';
import type {SiteDataset,MatrixPage} from './site-data';
import type {Overview} from './types';
import type {PageSeed,BakedPageSeed} from './page-seed';
import type {Result,PlatformChoice,BenchmarkPage,PlatformList} from './benchmark-types';
import type {ViewCell} from './view-contract';
import {shortVersion} from '../version-identity';
import {selectPlatformEngineVersions} from '../latency';
import {platformGroups,historyPlatforms} from './platform-groups';
import {MACHINE_NAMES} from './machine-label';
import {featureResults} from './feature-results';
export type PageScope={machine:MachineId;snapshot:'s1'|'s2';metric:MetricKey;hide:Partial<Record<CfgId,boolean>>;baseline:CfgId;weighting:'corpus'|'workload';cohortMode?:'shared'|'per-engine';average?:'geo'|'mean';search?:string;tag?:string|null;sortBy?:{id:CfgId;dir:1|-1}|null;workload?:string};
export const apiView=$state({baked:false,phaseLoading:false,serverAggregates:false,ready:false,loading:false,error:'',pageLoading:false,pageError:'',page:null as MatrixPage|null,cursors:[''],pageIndex:0,aggregates:{} as Record<string,Overview>,aggregateErrors:{} as Record<string,string>,coverage:{} as Partial<Record<CfgId,[number,number,number,number,number]>>,precomputed:{} as Record<string,CompactAggregate>,historyRevision:'',historyLoading:false,historyLoaded:{} as Partial<Record<MachineId,boolean>>});
/** History arrives after the main dataset; true while the selected machine's history is still on its way. */
export const historyPending=(machine:MachineId)=>!apiView.ready||(apiView.historyLoading&&!apiView.historyLoaded[machine]);
export const aggregateKey=(scope:Scope,metric:string)=>JSON.stringify([scope.machine,scope.snapshot||'s1',scope.baseline,scope.weighting,scope.cohortMode||'shared',scope.average||'geo',Object.keys(scope.hide).filter(k=>scope.hide[k as CfgId]).sort(),metric]);
let abort:AbortController|undefined;
let machines:MachineId[]=[];
const slots=new Map<string,CfgId>();
const wagoToolchains = new Map([
 ['wago-go', 'go'],
 ['wago-tinygo', 'tinygo'],
]);
const isLegacyWagoAlias = (engine: string) =>
 engine.startsWith('wago-') && !wagoToolchains.has(engine) && !isLocalComparison(engine);
const hasBothWagoToolchains = (engines: Iterable<string>) => {
 const available = new Set(engines);
 return [...wagoToolchains.keys()].every(engine => available.has(engine));
};
const plannedBackends:Record<string,string>={'submilli':'interpreter','v8-liftoff':'liftoff','wasmtime-winch':'winch','wasmer-llvm':'llvm-jit','wasmer-singlepass':'singlepass-jit','wasmer-cranelift':'cranelift-jit','chicory-jit':'jvm-bytecode-compiler','endive-interpreter':'jvm-interpreter','endive-jit':'jvm-bytecode-compiler','wazy':'native-jit','chasm':'jvm-interpreter','wizard-v3-int':'v3-interpreter','wizard-fast-int':'fast-interpreter','wizard-spc':'spc','graalwasm':'truffle-graal','zwasm-interpreter':'interpreter','zwasm-jit':'jit','wazero-interpreter':'interpreter','wamr':'interpreter','wamr-fast-jit':'fast-jit','wamr-llvm-jit':'llvm-jit','wasmedge':'interpreter','wasmedge-jit':'jit','wasmi':'interpreter','wasm3':'interpreter','chicory':'interpreter','wasm2c-gcc':'GCC','w2c2-gcc':'GCC','wasm2go':'native-go-aot','jsc':'OMG (forced tier-up)','libwasm':'interpreter','libwasm-jit':'optimizing-jit-tiered','spidermonkey':'ion-only'};
const status=(s:string):ViewCell['st']=>s==='not-measured'?'nm':s==='unavailable'?'unavail':s as ViewCell['st'];
function slot(engine:string):CfgId{
 const previous=slots.get(engine);if(previous)return previous;
 let id=Object.entries(legacySlots).find(([_,v])=>v===engine)?.[0] as CfgId|undefined;
 if(wagoToolchains.has(engine)||isLocalComparison(engine))id=`engine:${engine}`;
 if(engine==='wago-main')id='G';
 if(engine==='wago-beta.12')id='B';
 if(engine==='wago-beta.11')id='C';
 if(!id){const available='HIJKMNOPQRS'.split('').find(c=>!CFG.some(x=>x.id===c));id=available?available as CfgId:`engine:${engine}`}
 if(!CFG.some(c=>c.id===id)){
  const marker=engineMarker(engine);
  const runtime=marker.runtime;
  const template=CFG.find(c=>c.rt===runtime);
  const toolchain=wagoToolchains.get(engine);
  const cfg={...template,id,rt:runtime,ver:'not collected',be:plannedBackends[engine]||'',kind:'',col:marker.color,hollow:marker.pattern==='hollow',pattern:marker.pattern,interp:/interpreter/.test(plannedBackends[engine]||''),label:toolchain||plannedBackends[engine]||''} as Cfg;
  Object.defineProperty(cfg,'ver',{enumerable:true,get:()=> (viewData.hosts.m1.configurations[cfg.id]||viewData.hosts.m2.configurations[cfg.id]||viewData.hosts.m3.configurations[cfg.id])?.version?shortVersion((viewData.hosts.m1.configurations[cfg.id]||viewData.hosts.m2.configurations[cfg.id]||viewData.hosts.m3.configurations[cfg.id])!.version):'not collected'});
  Object.defineProperty(cfg,'be',{enumerable:true,get:()=>toolchain||(viewData.hosts.m1.configurations[cfg.id]||viewData.hosts.m2.configurations[cfg.id]||viewData.hosts.m3.configurations[cfg.id])?.backend||plannedBackends[engine]||''});
  registerConfiguration(cfg);
 }
 WF[id]=1;slots.set(engine,id);return id;
}
for(const engine of ['wago',...wagoToolchains.keys(),'wasmtime','wasmtime-winch','wasmer-singlepass','wasmer-llvm','wazero','wazero-interpreter','v8','wavm','spidermonkey','jsc','wasmi','wamr','wamr-fast-jit','wamr-llvm-jit','wasm3','wasmedge','wasmedge-jit','chicory','wasm2go','wasm2c-gcc','w2c2-gcc','libwasm','libwasm-jit','wasmer-cranelift','chicory-jit','endive-interpreter','endive-jit','wazy','chasm','wizard-v3-int','wizard-fast-int','wizard-spc','graalwasm','zwasm-interpreter','zwasm-jit','submilli'])slot(engine);
let compactClient=new CompactClient();
let buildPath:string|undefined;
async function get<T>(path:string,signal:AbortSignal,revalidate=false):Promise<T>{return compactClient.load<T>(path,signal,revalidate)}
async function rows(platform:string,phase:string,signal:AbortSignal,history=false,corpus='',phases:string[]=[],delta=false,engine=''){
 let limit=phase==='*'?16384:4096;
 for(let attempt=0;;attempt++){
  const all:ScalarResult[]=[];let offset=0;let revision='';let dataRevision:string|undefined;let activeVersions=true;
  try{do{
   const query=new URLSearchParams({platform,...(phase==='*'?{}:{phase}),limit:String(limit),...(corpus?{corpus}:{}),...(phases.length?{phases:phases.join(',')}:{}),...(delta?{delta:'1'}:{}),...(engine?{engine}:{}),...(offset?{offset:String(offset),revision}:{})});
   const page=await get<CompactMatrix>((history?'/api/timeline?':phase==='*'?'/api/table?':'/api/matrix?')+query,signal);
   if(dataRevision&&page.dataRevision&&dataRevision!==page.dataRevision)throw Object.assign(Error('Data changed during loading'),{status:409});dataRevision=page.dataRevision;activeVersions=activeVersions&&page.schema===4;
   all.push(...await unpackMatrixAsync(page,signal));revision=page.revision;offset=page.nextOffset??0;
   if(all.length>1000000)throw Error('Measurement scope exceeds display limit');
  }while(offset);return Object.assign(all.filter(row=>!['wasm2js','deno','wasm2rs','endive-redline'].includes(row.engine)),{dataRevision,activeVersions});
  }catch(error){if((error as {status?:number}).status===422&&phase==='*'&&limit>256){limit=Math.floor(limit/2);signal.throwIfAborted();continue;}if((error as {status?:number}).status!==409||attempt>=3)throw error;compactClient.invalidate();signal.throwIfAborted();}
 }
}
type Summary={revision:string;platforms:(PlatformChoice&{capturedAt?:string;importedAt?:string;revision?:string;latestRevision?:string;historyRevision?:string;latestRows?:number;latestTimingSamples?:number;allTimingSamples?:number})[]};
let summary:Summary|undefined;
let summaryCheckedAt=0;
const metadataMachines=new Map<MachineId,string>();
const bakedMachines=new Set<MachineId>();
const machineRevision=(machine:MachineId,value=summary)=>JSON.stringify(platformTargets.find(target=>target.machine===machine)?.platforms.map(id=>{const p=value?.platforms.find(p=>p.id===id);return p?.latestRevision||p?.revision||value?.revision}));
const machineHistoryRevision=(machine:MachineId,value=summary)=>JSON.stringify(platformTargets.find(target=>target.machine===machine)?.platforms.map(id=>{const p=value?.platforms.find(p=>p.id===id);return [p?.latestRevision||p?.revision||value?.revision,p?.historyRevision||p?.revision||value?.revision]}));
const loadedMachines=new Map<MachineId,string>();
const loadedPhases=new Map<MachineId,Set<string>>();
const phaseNames=['compile','instantiate','first-call','steady'];
function wantedMainPhases(){
 const phases=new Set(['compile','steady']);
 const ofMetric=(metric:string)=>(({compile:'compile',rssCompile:'compile',inst:'instantiate',rssInst:'instantiate',first:'first-call'} as Record<string,string>)[metric]||'steady');
 phases.add(ofMetric(ui.metric));
 for(const rule of ui.runtimeFilters.rules)phases.add(ofMetric(rule.metric));
 const drawer=ui.drawer;
 if(drawer?.type==='cell')phases.add(ofMetric(drawer.m));
 if(drawer?.type==='aggregate'){
  if(drawer.group==='lat')phases.add(phaseNames[drawer.col]||'steady');
  if(drawer.group==='mem')for(const p of drawer.col===3?phaseNames:[['compile','instantiate','steady'][drawer.col]||'steady'])phases.add(p);
 }
 return phaseNames.filter(p=>phases.has(p));
}
let platformTargets:{platforms:string[];machine:MachineId}[]=[];
let historyAbort:AbortController|undefined;
let historyScope='';
function historicalQuery(scope:PageScope,metric:OtMetricKey,workload='',source=datasetView.current){
 const target=platformTargets.find(target=>target.machine===scope.machine);if(!target)return null;
 const engines=Object.entries(source.configurations).filter(([id])=>!scope.hide[id as CfgId]&&!!source.hosts[scope.machine].configurations[id as CfgId]).map(([,engine])=>engine);
 const compatible=historyPlatforms(target.platforms.map(id=>summary!.platforms.find(p=>p.id===id)!));
 return new URLSearchParams({platform:compatible[0].id,platforms:compatible.map(p=>p.id).join(','),metric,engines:engines.join(','),baseline:source.configurations[scope.baseline]||'',weighting:scope.weighting,cohort:scope.cohortMode||'shared',average:scope.average||'geo',from:apiHistory.from,to:apiHistory.until,...(workload?{workload}:{})});
}
function rememberHistoryChange(key:string,change:import('./compact-history').HistoricalChange,metric:OtMetricKey){
 const value=scaledChange(change,metric);if(!value||!change.fromDate||!change.toDate)return;
 apiHistory.changes[JSON.stringify([key,slot(change.engine),change.fromDate,change.toDate])]=value;
}
function registerHistoricalSummary(scope:PageScope,result:HistoricalSummary,workload=''){
 result=carryLatestAvailable(result);
 const key=historyKey(scope,result.metric,workload);
  const history=emptyView().history[scope.machine];history.workloads=result.workloads||[];
  const timeline:Timeline={revision:result.revision,items:[],changes:[],reference:history.workloads.length,policy:'Fixed current reference cohort; matched comparisons',timeAxis:'source snapshot date',uncertainty:'Not inferred'};
  for(const point of result.items){
   const releases:NonNullable<typeof history.points[number]['releases']>={};
   const lanes:Timeline['items'][number]['lanes']=[];
   for(const lane of point.lanes){
    const cid=slot(lane.engine);apiHistory.slots[cid]=lane.engine;
    const version=lane.source?.kind==='release'?(lane.source.ref||lane.version):lane.source?.revision||lane.version;
    history.versions[cid]||=result.items.map(()=> 'not collected');history.versions[cid][timeline.items.length]=version;
    history.sources||={};history.sources[cid]||=result.items.map(()=>undefined);history.sources[cid]![timeline.items.length]=lane.source;
    if(lane.source?.kind==='release')releases[cid]={version,publishedAt:point.date,url:lane.source.repository};
    lanes.push({track:lane.engine,calls:lane.calls,value:lane.value,measured:lane.count,reference:lane.reference,version,configuration:lane.engine,collectedAt:lane.latestCreated,role:'retrospective-revision',release:null,sourceReports:0,reports:[],evidence:lane.fingerprint,...(lane.carried?{carried:lane.carried}:{})});
    if(lane.previous)rememberHistoryChange(key,{...lane.previous,engine:lane.engine},result.metric);if(lane.first)rememberHistoryChange(key,{...lane.first,engine:lane.engine},result.metric);
   }
   history.points.push({date:point.date,revision:result.revision,status:'measured',...(Object.keys(releases).length?{releases}:{})});
   timeline.items.push({date:point.date,lanes});
  }

 apiHistory.series[key]=timeline;apiHistory.active[scope.machine+'|'+result.metric]=key;apiHistory.captureDates[scope.machine+'|'+result.metric+'|'+workload]=result.items.map(p=>p.date);
 return history;
}
async function refreshHistory(scope:PageScope,metric:OtMetricKey,workload=''){
 const query=historicalQuery(scope,metric,workload);if(!query)return;
 const key=historyKey(scope,metric,workload);
 const requestScope=JSON.stringify([key,query.get('platforms'),query.get('platforms')!.split(',').map(id=>{const p=summary?.platforms.find(p=>p.id===id);return [p?.latestRevision,p?.historyRevision]})]);if(historyScope===requestScope)return;
 historyAbort?.abort();apiView.historyLoading=true;apiHistory.loading=true;apiHistory.error='';historyAbort=new AbortController();const signal=historyAbort.signal;
 apiView.historyLoaded[scope.machine]=false;
 try{
  const result=await get<HistoricalSummary>('/api/history/summary?'+query,signal);signal.throwIfAborted();
  const history=registerHistoricalSummary(scope,result,workload);
  if(metric==='cov'){const extra=new URLSearchParams(query);extra.set('metric','exec');const execution=await get<HistoricalSummary>('/api/history/summary?'+extra,signal);signal.throwIfAborted();registerHistoricalSummary(scope,execution,workload)}
  const previousEnd=Math.max(0,datasetView.current.history[scope.machine].points.length-1),followEnd=ui.histTo>=previousEnd;
  apiHistory.compact=true;
  const keys=Object.keys(apiHistory.series);while(keys.length>24){const oldest=keys.shift()!;delete apiHistory.series[oldest];for(const change of Object.keys(apiHistory.changes))if(JSON.parse(change)[0]===oldest)delete apiHistory.changes[change]}
  datasetView.current={...datasetView.current,history:{...datasetView.current.history,[scope.machine]:history}};datasetView.generation++;
  apiView.historyLoaded[scope.machine]=true;historyScope=requestScope;
  if(scope.machine===ui.machine){const end=Math.max(0,history.points.length-1);ui.histTo=followEnd?end:Math.min(ui.histTo,end);ui.histFrom=Math.min(ui.histFrom,ui.histTo)}
 }catch(error){if(!signal.aborted){apiHistory.error=String(error);apiView.aggregateErrors.history=String(error)}}finally{if(!signal.aborted){apiView.historyLoading=false;apiHistory.loading=false}}
}
let comparisonAbort:AbortController|undefined;
let comparisonScope='';
export async function loadHistoryComparison(scope:PageScope,metric:OtMetricKey,fromDate:string,toDate:string,workload=''){
 if(!fromDate||!toDate||fromDate===toDate)return;
 const query=historicalQuery(scope,metric,workload);if(!query)return;
 const key=historyKey(scope,metric,workload),revision=apiHistory.series[key]?.revision;if(!revision)return;
 const requestScope=JSON.stringify([key,revision,fromDate,toDate]);if(comparisonScope===requestScope)return;
 comparisonAbort?.abort();comparisonAbort=new AbortController();const signal=comparisonAbort.signal;
 query.set('fromDate',fromDate);query.set('toDate',toDate);
 try{const result=await get<HistoricalComparison>('/api/history/comparison?'+query,signal);signal.throwIfAborted();if(result.revision!==revision){historyScope='';await refreshHistory(scope,metric,workload);return}for(const change of result.items)rememberHistoryChange(key,change,metric);comparisonScope=requestScope}
 catch(error){if(!signal.aborted)apiHistory.error=String(error)}
}
export async function connectSite(_origin='',_revision?:string,retry=0){
 abort?.abort();abort=new AbortController();const signal=abort.signal;apiView.loading=true;apiView.error='';
 try{
  const checkpoint=computationCheckpoint(signal);
  const refresh=!summary||Date.now()-summaryCheckedAt>15000;
  // A page baked at the current publication needs no summary request at startup;
  // the periodic refresh checks for newer results.
  const fresh=refresh?await get<Summary>('/api/summary',signal,true):summary!;
  if(refresh)summaryCheckedAt=Date.now();
  if(summary&&summary.revision!==fresh.revision){
   for(const p of fresh.platforms){const previous=summary.platforms.find(old=>old.id===p.id);
    const latestChanged=(previous?.latestRevision||previous?.revision||summary.revision)!==(p.latestRevision||p.revision||fresh.revision);
    const historyChanged=(previous?.historyRevision||previous?.revision||summary.revision)!==(p.historyRevision||p.revision||fresh.revision);
    compactClient.invalidate(path=>{const url=new URL(path,'http://localhost');return (url.searchParams.get('platform')===p.id||(url.searchParams.get('platforms')?.split(',').includes(p.id)??false))&&(url.pathname==='/api/timeline'?historyChanged:url.pathname.startsWith('/api/history/')?(historyChanged||latestChanged):latestChanged&&url.pathname!=='/api/observation')});
    // Averages merge every environment of a machine and are keyed by its newest one.
    const group=platformGroups(fresh.platforms).find(g=>g.platforms.some(x=>x.id===p.id))?.platforms.map(x=>x.id)||[p.id];
    if(latestChanged)for(const [key,result] of Object.entries(apiView.precomputed))if(group.includes(result.platform))delete apiView.precomputed[key];
   }
  }
  summary=fresh;apiView.historyRevision=fresh.revision;
  const platforms:PlatformList={revision:fresh.revision,items:fresh.platforms};
  platformTargets=platformGroups(platforms.items).map(group=>({machine:group.machine,platforms:group.platforms.map(p=>p.id)}));
  machines=platformTargets.map(group=>group.machine);
  if(!machines.includes(ui.machine)&&machines.length)ui.machine=machines[0];
  const pagePath=buildPath??(typeof location==='undefined'?'':location.pathname);
  const light=['/','/health','/health/','/history','/history/'].includes(pagePath)&&!ui.drawer;
  const selectedRevision=machineRevision(ui.machine,fresh);
  const pathname=pagePath.replace(/\/$/,'');
  // Workload pages of the main corpus open from the Benchmarks snapshot.
  const mainWorkload=pathname.startsWith('/bench/')&&!pathname.startsWith('/bench/features/');
  const corpus=pathname==='/benchmarks'||mainWorkload||buildPath!==undefined&&pathname==='/compare'?'main':pathname==='/features'?'features':'';
  const captureRevision=selectedRevision+'|'+corpus;
  if(bakedMachines.has(ui.machine)&&ui.drawer&&ui.drawer.type!=='cell'){loadedMachines.delete(ui.machine);metadataMachines.delete(ui.machine)}
  datasetView.current.statistics.timingSamples=fresh.platforms.reduce((n,p)=>n+(p.latestTimingSamples||0),0);
  datasetView.current.statistics.allTimingSamples=fresh.platforms.reduce((n,p)=>n+(p.allTimingSamples||0),0);
  for(const target of platformTargets){const p=fresh.platforms.find(p=>p.id===target.platforms[0]);if(p){const host=datasetView.current.hosts[target.machine];host.capturedAt=p.capturedAt;host.importedAt=p.importedAt;host.latestRows=p.latestRows}}
  const startupPage=pathname==='/benchmarks'||mainWorkload?'benchmarks':pathname==='/features'?'features':pathname==='/history'?'history':null;
  const needsStartup=startupPage==='features'||startupPage==='benchmarks'?loadedMachines.get(ui.machine)!==captureRevision:metadataMachines.get(ui.machine)!==selectedRevision||!apiView.historyLoaded[ui.machine];
  if(buildPath===undefined&&startupPage&&needsStartup&&!ui.drawer&&await loadStartupSnapshot(startupPage,ui.machine,signal))return;
  if(light){
   if(metadataMachines.get(ui.machine)===selectedRevision){apiView.ready=true;return}
   const view={...datasetView.current,hosts:{...datasetView.current.hosts},reports:{...datasetView.current.reports},statistics:{...datasetView.current.statistics}};
   for(const {machine,platforms:group} of platformGroups(platforms.items)){
    const p=group[0] as Summary['platforms'][number];view.hosts[machine]={...view.hosts[machine],label:MACHINE_NAMES[machine],os:`${p.os}/${p.arch} · ${p.kernel}`,policy:{cores:String(p.cores),memory:p.memoryBytes?`${(p.memoryBytes/1024**3).toFixed(1)} GiB`:'not collected'},capturedAt:p.capturedAt,importedAt:p.importedAt,latestRows:p.latestRows};
   }
   const platform=platformTargets.find(target=>target.machine===ui.machine)!.platforms[0];
   const group=platformTargets.find(target=>target.machine===ui.machine)!.platforms;
   const metadata=await get<CompactAggregate>('/api/aggregates?'+new URLSearchParams({platform,...(group.length>1?{platforms:group.join(',')}:{}),metric:'steady'}),signal);
   const host=view.hosts[ui.machine];host.configurations={};
   const splitWago=hasBothWagoToolchains(metadata.cards.map(card=>card.engine));
   for(const card of metadata.cards){
    if(splitWago&&(card.engine==='wago'||isLegacyWagoAlias(card.engine)))continue;
    const cid=slot(card.engine),cfg=CB[cid];view.configurations[cid]=card.engine;host.configurations[cid]={runtime:cfg.rt,version:card.version,backend:card.backend,source:card.source};if(card.latestCreated){const report=card.latestCreated+'|'+card.engine;view.reports[report]={runId:report,created:card.latestCreated,evidence:'',sha256:'',options:{},codeRecords:[],configurations:[card.engine],host:ui.machine}}}
   view.applicationConfigurations=[...slots.values()];view.statistics={...view.statistics,machines:platformTargets.length,measuredWorkloads:metadata.workloads?.length,timingSamples:fresh.platforms.reduce((n,p)=>n+(p.latestTimingSamples||0),0),allTimingSamples:fresh.platforms.reduce((n,p)=>n+(p.allTimingSamples||0),0)};
   signal.throwIfAborted();datasetView.current=view;datasetView.generation++;metadataMachines.set(ui.machine,selectedRevision);apiView.ready=true;
   if(!pagePath.startsWith('/history'))await loadOverview({...ui.scope,machine:ui.machine,snapshot:ui.snap,metric:ui.metric},'steady','',signal);return;
  }
  const reuse=loadedMachines.get(ui.machine)===captureRevision;
  const wanted=corpus==='main'&&buildPath===undefined&&!mainWorkload?wantedMainPhases():phaseNames;
  const previousPhases=reuse?loadedPhases.get(ui.machine):undefined;
  if(reuse&&wanted.every(p=>previousPhases?.has(p))){apiView.serverAggregates=pathname==='/benchmarks';apiView.ready=true;return}
  const missing=corpus==='main'?wanted.filter(p=>!previousPhases?.has(p)):[];
  apiView.phaseLoading=apiView.ready;
  const view={...datasetView.current,hosts:{...datasetView.current.hosts},reports:{...datasetView.current.reports},featureVersions:{...datasetView.current.featureVersions}};const catalogue=new Map<string,Bench>();const historyTargets:{platforms:string[];machine:MachineId}[]=[];let timingSamples=0;let timingSamplesComplete=true;
  for(const {machine,platforms:group} of platformGroups(platforms.items)){
   const platform=group[0];
   const host=(machine===ui.machine?{...view.hosts[machine],configurations:reuse?{...view.hosts[machine].configurations}:{},snapshots:reuse?{s1:{...view.hosts[machine].snapshots.s1},s2:{...view.hosts[machine].snapshots.s2}}:{s1:{},s2:{}}}:{...view.hosts[machine]}) as typeof view.hosts[MachineId];
   view.hosts[machine]=host;host.capturedAt=(platform as Summary['platforms'][number]).capturedAt;host.importedAt=(platform as Summary['platforms'][number]).importedAt;host.latestRows=(platform as Summary['platforms'][number]).latestRows;host.label=MACHINE_NAMES[machine];host.os=`${platform.os}/${platform.arch} · ${platform.kernel}`;host.policy={cores:String(platform.cores),memory:platform.memoryBytes?`${(platform.memoryBytes/1024**3).toFixed(1)} GiB`:'not collected'};
   if(machine!==ui.machine)continue;
   view.featureVersions[machine]=[];
   const normalize=(row:ScalarResult):ScalarResult=>isLegacyWagoAlias(row.engine)?{...row,engine:'wago'}:row;
   const current=await Promise.all(group.map(async platform=>{
    const delta=reuse&&corpus==='main';
    const table=await rows(platform.id,'*',signal,false,corpus,missing,delta);
    // Production prerender can run against the API from the previous release,
    // whose unfiltered table groups the two Wago engines into one.
    if(buildPath!==undefined){
     const present=[...wagoToolchains.keys()].filter(engine=>table.some(row=>row.engine===engine));
     if(present.length===1){
      const other=[...wagoToolchains.keys()].find(engine=>engine!==present[0])!;
      const extra=await rows(platform.id,'*',signal,false,corpus,missing,delta,other);
      if(extra.dataRevision!==table.dataRevision)throw Object.assign(Error('Dataset changed while loading'),{changed:true});
      for(const row of extra)table.push(row);
     }
    }
    return table;
   }));
   if(current.some((rows,i)=>rows.dataRevision&&rows.dataRevision!==(group[i] as Summary['platforms'][number]).latestRevision))throw Object.assign(Error('Dataset changed while loading'),{changed:true});
   const normalized=current.flat().map(normalize);
   // Current application benchmarks use the two toolchain series once both
   // are available. Legacy Wago remains available for feature evidence.
   const splitWago=hasBothWagoToolchains([
    ...Object.keys(host.configurations).map(id=>view.configurations[id as CfgId]),
    ...normalized.filter(row=>!row.workload.startsWith('features/')).map(row=>row.engine),
   ]);
   const raw=splitWago?normalized.filter(row=>row.engine!=='wago'||row.workload.startsWith('features/')):normalized;
   // Schema 4 already selected each engine's current snapshot. Multiple physical
   // platform records still need a merged selection, as do older API servers.
   const platformOrder=group.map(platform=>platform.id);
   const all=current.length===1&&current[0].activeVersions?raw:[...selectPlatformEngineVersions(raw.filter(row=>!row.workload.startsWith('features/')),platformOrder),...selectPlatformEngineVersions(raw.filter(row=>row.workload.startsWith('features/')),platformOrder)] as ScalarResult[];
   historyTargets.push({platforms:group.map(p=>p.id),machine});
   if(reuse)for(const b of view.catalogue)catalogue.set(b.id,b);
   const phases=new Map<string,Set<string>>();
   for(const row of all){const key=JSON.stringify([row.engine,row.workload]);const set=phases.get(key)||new Set<string>();set.add(row.phase);phases.set(key,set);const pause=checkpoint();if(pause)await pause;}
   for(const row of all){
    const pause=checkpoint();if(pause)await pause;
    if(row.latencyStatus==='ok'){if(row.samplesNs?.length||row.timingSamples)timingSamples+=row.samplesNs?.length||row.timingSamples||0;else timingSamplesComplete=false;}
    const cid=slot(row.engine);const cfg=CB[cid];const prevScorp=host.configurations[cid]?.scorp;if(!host.configurations[cid]||!reuse&&!row.workload.startsWith('features/'))host.configurations[cid]={runtime:cfg.rt,version:isLegacyWagoAlias(row.engine)?row.engine.slice(5)+' · '+row.version:row.version,backend:row.backend,source:row.source,scorp:row.scorp??prevScorp};else if(row.scorp&&!prevScorp)host.configurations[cid]={...host.configurations[cid]!,scorp:row.scorp};view.configurations[cid]=row.engine;
    const report=row.capturedAt+'|'+row.engine;view.reports[report]={runId:report,created:row.capturedAt,evidence:'',sha256:'',options:{},codeRecords:[],configurations:[row.engine],host:machine};
    // Host-call mechanism workloads feed the call-latency view only; they are not listed as workloads.
    if(!row.workload.startsWith('mechanisms/')&&!catalogue.has(row.workload))catalogue.set(row.workload,{id:row.workload,artifactSha256:row.artifactSha256,baseline:row.display?.tags?.includes('baseline'),tags:row.display?.tags||[],kb:row.display?.bytes?row.display.bytes/1024:null,ms:null,group:row.display?.group||(row.workload.startsWith('mechanisms/')?'Host calls':row.workload.split('/')[1]||'Other workloads'),purpose:row.display?.purpose||undefined,abi:row.display?.abi||'',src:row.display?.source,reset:row.display?.reset,evidenceScope:phases.get(JSON.stringify([row.engine,row.workload]))?.has('steady')?'execution':phases.get(JSON.stringify([row.engine,row.workload]))?.has('instantiate')?'compile-and-instantiate':'compile-only'});
    const base={report,created:row.capturedAt,contract:row.contractSha256,configuration:row.engine,observationId:row.observationId,platformId:row.platformId,asOf:row.source?.asOf};
    const phase=({compile:'compile',instantiate:'inst','first-call':'first',steady:'steady'} as const)[row.phase];
    host.snapshots.s1[`${row.workload}|${cid}|${phase}`]={...base,latencySummary:row.latencySummary,...(row.sampleStats?{sampleStats:{count:row.sampleStats.count,mean:row.sampleStats.mean/1e6,stdDev:row.sampleStats.stdDev==null?null:row.sampleStats.stdDev/1e6,min:row.sampleStats.min/1e6,max:row.sampleStats.max/1e6}}:{}),sampling:row.sampling,samples:row.samplesNs?.map(value=>value/1e6),st:status(row.latencyStatus),...(row.latencyNs!=null?{v:row.latencyNs/1e6}:{})};
    const memory=({compile:'rssCompile',instantiate:'rssInst','first-call':'rssFirst',steady:'rss'} as const)[row.phase];
    host.snapshots.s1[`${row.workload}|${cid}|${memory}`]={...base,st:status(row.memoryStatus),...(row.peakRssBytes!=null?{v:row.peakRssBytes/1024**2}:{})};
   }
   for(const engine of new Set(all.filter(r=>r.workload.startsWith('features/')).map(r=>r.engine))){
    const measurements=all.filter(r=>r.engine===engine&&r.workload.startsWith('features/'));
    const first=measurements[0],cid=slot(engine),runtime=CFG.find(c=>c.id===cid)!.rt;
    const features=featureResults(measurements);
    view.featureVersions[machine].push({id:engine,identity:first.version,channel:first.source?.kind==='release'?'stable':'development',version:first.source?.ref||first.version,source:first.source?.repository||'',revision:first.source?.revision||null,collectedAt:measurements.map(r=>r.capturedAt).sort().at(-1)!,description:{runtime,runtime_version:first.version,backend:first.backend,source:first.source},features});
   }
   view.history[machine]=datasetView.current.history[machine];

  }
  if(signal.aborted)return;
  view.catalogue=[...new Map([...view.catalogue,...catalogue.values()].map(b=>[b.id,b])).values()];view.applicationConfigurations=[...new Set([...slots.values()])];view.statistics={machines:platformTargets.length,timingSamples:fresh.platforms.reduce((n,p)=>n+(p.latestTimingSamples||0),0),allTimingSamples:fresh.platforms.reduce((n,p)=>n+(p.allTimingSamples||0),0)};
  if(!apiView.ready&&typeof location!=='undefined'){const shown=new URL(location.href).searchParams.get('rt');if(shown){const ids=shown.split(',');ui.hide=Object.fromEntries(CFG.map(c=>[c.id,!ids.includes(c.id)]));}}
  if(pathname==='/benchmarks'){
   try{await loadOverviews({...ui.scope,machine:ui.machine,snapshot:ui.snap,metric:ui.metric},['compile','inst','first','steady','rssCompile','rssInst','rss','rssAverage'],signal,view)}
   catch(error){signal.throwIfAborted();if((error as {changed?:boolean}).changed)throw error;for(const metric of ['compile','inst','first','steady','rssCompile','rssInst','rss','rssAverage'])apiView.aggregateErrors[aggregateKey(ui.scope,metric)]=String(error)}
  }
  signal.throwIfAborted();apiView.serverAggregates=pathname==='/benchmarks';
  bakedMachines.delete(ui.machine);datasetView.current=view;sortCFG();datasetView.revision='';datasetView.generation++;apiView.ready=true;loadedMachines.set(ui.machine,captureRevision);loadedPhases.set(ui.machine,new Set([...(previousPhases||[]),...wanted]));
  if(!machines.includes(ui.machine)&&machines.length)ui.machine=machines[0];datasetView.machine=ui.machine;
 }catch(error){if(!signal.aborted&&(error as {changed?:boolean}).changed&&retry<2){summaryCheckedAt=0;loadedMachines.delete(ui.machine);compactClient.invalidate();return connectSite(_origin,_revision,retry+1)}if(!signal.aborted)apiView.error=String(error)}finally{if(!signal.aborted){apiView.loading=false;apiView.phaseLoading=false}}
}
export async function loadCellSamples(machine:MachineId,snapshot:'s1'|'s2',workload:string,cid:CfgId,metric:MetricKey,signal:AbortSignal){
 const cell=datasetView.current.hosts[machine].snapshots[snapshot][`${workload}|${cid}|${metric}`];
 if(!cell?.observationId||!cell.platformId||cell.reproduction)return;
 const query=new URLSearchParams({platform:cell.platformId,id:String(cell.observationId),...(cell.asOf?{asOf:cell.asOf}:{})});
 const result=await get<Result>('/api/observation?'+query,signal);
 signal.throwIfAborted();
 const current=datasetView.current,host=current.hosts[machine],key=`${workload}|${cid}|${metric}`;
 if(host.snapshots[snapshot][key]?.observationId!==cell.observationId)return;
 const updated={...cell,samples:result.samplesNs?.map(value=>value/1e6),sampling:result.sampling,reproduction:{artifact:result.artifactSha256,contract:result.contractSha256,source:result.source}};
 datasetView.current={...current,hosts:{...current.hosts,[machine]:{...host,snapshots:{...host.snapshots,[snapshot]:{...host.snapshots[snapshot],[key]:updated}}}}};
}
export function firstMachine(){return machines[0]}
/** Baking talks to the live API, which can briefly time out while it publishes; retry reads before failing the build. */
async function bakeFetch(url:URL,options?:RequestInit):Promise<Response>{
 const read=!options?.method||options.method==='GET';
 for(let attempt=1;;attempt++){
  try{
   const response=await fetch(url,options);
   if(!read||response.status<500||attempt>=4)return response;
  }catch(error){if(!read||attempt>=4||options?.signal?.aborted)throw error}
  await new Promise(resolve=>setTimeout(resolve,1000*2**(attempt-1)));
 }
}
/** Build uses the same conversion and ranking code as live API loads. */
export async function bakePageSeed(origin:string,path:string,machine:MachineId='m1'):Promise<BakedPageSeed>{
 closeSite();
 compactClient=new CompactClient((resource,options)=>bakeFetch(new URL(String(resource),origin),options));
 summary=undefined;summaryCheckedAt=0;bakedMachines.clear();loadedMachines.clear();loadedPhases.clear();metadataMachines.clear();
 apiView.precomputed={};apiView.aggregateErrors={};datasetView.current=emptyView();
 ui.machine=machine;ui.filterFeatures=path.replace(/\/$/,'')==='/features';ui.hide={};ui.weighting='workload';ui.snap='s1';ui.cohortMode='shared';ui.average='geo';ui.metric='steady';ui.drawer=null;
 buildPath=path;
 try{
  await connectSite();
  if(path==='/')await loadOverviews({...ui.scope,snapshot:ui.snap,metric:'steady'},['compile','inst','first','steady','rssAverage']);
  // Averages fetched while loading used the scope before results arrived; the
  // default runtime filters depend on those results, so bake that scope too.
  if(path.replace(/\/$/,'')==='/benchmarks')await loadOverviews({...ui.scope,snapshot:ui.snap,metric:ui.metric},['compile','inst','first','steady','rssCompile','rssInst','rss','rssAverage']);
  const capturedSummary=summary as Summary|undefined;
  if(apiView.error||!capturedSummary||!apiView.ready)throw Error(apiView.error||'No measurement snapshot available');
  if(Object.keys(apiView.aggregateErrors).length)throw Error('Could not bake averages: '+JSON.stringify(apiView.aggregateErrors));
  let history:BakedPageSeed['history'];
  if(path.replace(/\/$/,'')==='/history'){
   const query=historicalQuery({...ui.scope,machine:ui.machine,snapshot:ui.snap,metric:ui.metric},'exec')!;
   const result=await get<HistoricalSummary>('/api/history/summary?'+query,new AbortController().signal);
   history={query:query.toString(),summary:result};
  }
  // Retain display values; provenance and samples are retrieved when opened.
  const proposal=['simd','gc','memory64','threads'].find(id=>path.replace(/\/$/,'')==='/'+id);
  const view=datasetView.current;
  if(proposal)view.catalogue=view.catalogue.filter(b=>b.id.startsWith('features/'+proposal+'/'));
  const reports=new Set<string>();
  for(const host of Object.values(view.hosts))for(const snapshot of ['s1','s2'] as const){
   host.snapshots[snapshot]=Object.fromEntries(Object.entries(host.snapshots[snapshot]).filter(([key])=>(!proposal||key.startsWith('features/'+proposal+'/'))&&(!key.startsWith('features/')||['compile','steady','rss'].includes(key.split('|').at(-1)!))).map(([key,cell])=>{
    reports.add(cell.report);
    return [key,{st:cell.st,report:cell.report,...(cell.observationId?{observationId:cell.observationId,platformId:cell.platformId,asOf:cell.asOf}:{}),...(cell.v!=null?{v:cell.v}:{}),...(cell.latencySummary?{latencySummary:cell.latencySummary}:{})}];
   }));
  }
  for(const versions of Object.values(view.featureVersions))for(const version of versions){
   if(proposal)version.features=version.features.filter(f=>f.id===proposal);
   for(const feature of version.features){feature.reports=[];for(const contract of feature.contracts){contract.report='';contract.reasons=[]}}
  }
  view.reports=Object.fromEntries(Object.entries(view.reports).filter(([id])=>reports.has(id)||Object.values(apiView.precomputed).some(result=>result.cards.some(card=>(card.latestCreated||'')+'|'+card.engine===id))));
  return JSON.parse(JSON.stringify({schema:2,revision:capturedSummary.revision,machine:ui.machine,path,summary:capturedSummary,history,view:datasetView.current,slots:[...slots],precomputed:apiView.precomputed,loaded:[...loadedMachines],phases:[...loadedPhases].map(([m,p])=>[m,[...p]]),metadata:[...metadataMachines]}));
 }finally{buildPath=undefined;closeSite()}
}
const startupSnapshots=new Map<string,{revision:string;seed:BakedPageSeed|null}>();
async function loadStartupSnapshot(page:'benchmarks'|'features'|'history',machine:MachineId,signal:AbortSignal){
 const key=page+'|'+machine;
 const revision=JSON.stringify([machineRevision(machine),page==='history'?machineHistoryRevision(machine):'']);
 try{
  let cached=startupSnapshots.get(key);
  if(cached?.revision!==revision){
   const response=await fetch(`${base}/data/startup/${page}/${machine}.json`,{cache:'no-cache',signal:AbortSignal.any([signal,AbortSignal.timeout(10000)])});
   signal.throwIfAborted();
   cached={revision,seed:response.ok?decodeBakedSeed(await response.json()):null};
   startupSnapshots.set(key,cached);
  }
  const seed=cached.seed;
  if(!seed||seed.machine!==machine||machineRevision(machine,seed.summary)!==machineRevision(machine))return false;
  if(page==='history'&&(!seed.history||!canRestoreHistory(seed)||machineHistoryRevision(machine,seed.summary)!==machineHistoryRevision(machine)))return false;
  applyPageSeed(seed,true);
  return true;
 }catch(error){signal.throwIfAborted();startupSnapshots.set(key,{revision,seed:null});return false}
}
function historyQueryIdentity(query:URLSearchParams){
 const normalized=new URLSearchParams(query);normalized.delete('from');normalized.delete('to');
 normalized.set('engines',(normalized.get('engines')||'').split(',').sort().join(','));normalized.sort();return normalized.toString();
}
function canRestoreHistory(seed:BakedPageSeed){
 if(!seed.history||apiHistory.from!=='2024-10-01'||![localDate(),new URLSearchParams(seed.history.query).get('to')].includes(apiHistory.until))return false;
 const source={...datasetView.current,hosts:{...datasetView.current.hosts,[seed.machine]:seed.view.hosts[seed.machine]},configurations:{...datasetView.current.configurations,...seed.view.configurations}};
 const baseline=comparisonBaseline('A',Object.keys(source.hosts[seed.machine].configurations) as CfgId[]);
 const scope={...ui.scope,baseline,machine:seed.machine,snapshot:ui.snap,metric:ui.metric};
 return historyQueryIdentity(historicalQuery(scope,'exec','',source)!)===historyQueryIdentity(new URLSearchParams(seed.history.query));
}
function applyPageSeed(seed:BakedPageSeed,merge=false){
 if(!merge){
  summary=seed.summary;summaryCheckedAt=typeof window==='undefined'?0:Date.now();
  platformTargets=platformGroups(summary.platforms).map(group=>({machine:group.machine,platforms:group.platforms.map(p=>p.id)}));
  machines=platformTargets.map(group=>group.machine);
 }
 for(const [engine,id] of seed.slots){if(!slots.has(engine))slot(engine);if(slots.get(engine)!==id)throw Error('Snapshot engine slots changed')}
 const current=datasetView.current;
 datasetView.current=merge?{...current,catalogue:[...new Map([...current.catalogue,...seed.view.catalogue].map(row=>[row.id,row])).values()],applicationConfigurations:[...new Set([...current.applicationConfigurations,...seed.view.applicationConfigurations])],configurations:{...current.configurations,...seed.view.configurations},reports:{...current.reports,...seed.view.reports},hosts:{...current.hosts,[seed.machine]:seed.view.hosts[seed.machine]},featureVersions:{...current.featureVersions,[seed.machine]:seed.view.featureVersions[seed.machine]}}:seed.view;
 datasetView.machine=seed.machine;datasetView.generation++;
 if(!merge)ui.machine=seed.machine;
 bakedMachines.add(seed.machine);
 apiView.precomputed={...apiView.precomputed,...Object.fromEntries(Object.entries(seed.precomputed).filter(([,result])=>result.policy==='common-passes-v1'))};apiView.historyRevision=summary!.revision;apiView.serverAggregates=seed.path.replace(/\/$/,'')==='/benchmarks';
 if(!merge){loadedMachines.clear();loadedPhases.clear();metadataMachines.clear()}
 for(const [m,r] of seed.loaded)loadedMachines.set(m,r);
 for(const [m,p] of seed.phases)loadedPhases.set(m,new Set(p));
 for(const [m,r] of seed.metadata)metadataMachines.set(m,r);
 if(seed.history&&canRestoreHistory(seed)){
  historyAbort?.abort();apiHistory.error='';apiView.historyLoading=false;apiHistory.loading=false;
  const scope={...ui.scope,machine:seed.machine,snapshot:ui.snap,metric:ui.metric};
  const query=new URLSearchParams(seed.history.query);apiHistory.from=query.get('from')!;apiHistory.until=query.get('to')!;
  const history=registerHistoricalSummary(scope,seed.history.summary);
  const previousEnd=Math.max(0,datasetView.current.history[seed.machine].points.length-1),followEnd=ui.histTo<0||ui.histTo>=previousEnd;
  datasetView.current={...datasetView.current,history:{...datasetView.current.history,[seed.machine]:history}};
  apiHistory.compact=true;apiView.historyLoaded[seed.machine]=true;
  const currentQuery=historicalQuery(scope,'exec')!,key=historyKey(scope,'exec');
  historyScope=JSON.stringify([key,currentQuery.get('platforms'),currentQuery.get('platforms')!.split(',').map(id=>{const p=summary?.platforms.find(p=>p.id===id);return [p?.latestRevision,p?.historyRevision]})]);
  const end=Math.max(0,history.points.length-1);ui.histTo=followEnd?end:Math.min(ui.histTo,end);ui.histFrom=Math.min(ui.histFrom,ui.histTo);
 }
 apiView.baked=true;apiView.ready=true;apiView.error='';
}
export function activatePageSeed(seed:PageSeed|BakedPageSeed){
 if(seed.schema!==2)return;
 if(typeof window==='undefined'||!apiView.ready){applyPageSeed(seed);return}
 // In-app navigation: a baked page of the publication already loaded fills in
 // what this page needs without an API round trip or loading placeholders.
 if(seed.machine!==ui.machine||!summary||machineRevision(seed.machine,seed.summary)!==machineRevision(seed.machine))return;
 const baked=seed.loaded.find(([machine])=>machine===seed.machine)?.[1],phases=seed.phases.find(([machine])=>machine===seed.machine)?.[1]||[];
 if(baked&&loadedMachines.get(seed.machine)===baked&&phases.every(phase=>loadedPhases.get(seed.machine)?.has(phase)))return;
 applyPageSeed(seed,true);
}
export async function loadPage(_scope:PageScope,_index=0,_append=false){}
export async function loadCalls(_scope:PageScope){}
export async function loadWorkload(_scope:PageScope){}
export async function loadFeatures(_scope:PageScope,_feature?:string,_configuration?:string){if(bakedMachines.has(_scope.machine)){loadedMachines.delete(_scope.machine);metadataMachines.delete(_scope.machine);await connectSite()}}
export async function loadHistory(scope:PageScope,metric:OtMetricKey,workload='',_before?:string,_after?:string){await refreshHistory(scope,metric,workload)}
export async function loadProposal(_scope:PageScope,_feature:string){}
let reportAbort:AbortController|undefined;
export async function loadHistoryReport(scope:PageScope,metric:OtMetricKey,cid:CfgId,before:string,after:string,_cursor=''){
 const query=historicalQuery(scope,metric),engine=trackId(cid);if(!query||!engine||!before||!after)return;
 const timelineKey=historyKey(scope,metric),revision=apiHistory.series[timelineKey]?.revision;if(!revision)return;
 const key=JSON.stringify([timelineKey,cid,before,after,revision]);if(apiHistory.reportKey===key)return;
 reportAbort?.abort();reportAbort=new AbortController();const signal=reportAbort.signal;apiHistory.reportLoading=true;apiHistory.reportError='';
 query.set('engine',engine);query.set('fromDate',before);query.set('toDate',after);
 try{
  const result=await get<HistoricalReport>('/api/history/report?'+query,signal);signal.throwIfAborted();
  if(result.revision!==revision){historyScope='';await refreshHistory(scope,metric);return}
  apiHistory.compactReport=result;apiHistory.reportKey=key;
 }catch(error){if(!signal.aborted)apiHistory.reportError=String(error)}finally{if(!signal.aborted)apiHistory.reportLoading=false}
}

export async function loadOverview(scope:PageScope,metric:MetricKey|'rssAverage',feature='',signal?:AbortSignal){
 if(feature)return;await loadOverviews(scope,[metric],signal);
}
export async function loadOverviews(scope:PageScope,metrics:(MetricKey|'rssAverage')[],signal?:AbortSignal,preparedView?:typeof datasetView.current,expectedRevision?:string){
 scope={...scope,hide:{...scope.hide}};
 const target=platformTargets.find(target=>target.machine===scope.machine);if(!target||!metrics.length)return;
 const source=preparedView||viewData;const variants=metrics.length>1?['geo','mean'] as const:[scope.average||'geo'];
 if(metrics.every(metric=>variants.every(average=>!!apiView.precomputed[aggregateKey({...scope,average:average as 'geo'|'mean'},metric)]&&(!expectedRevision||apiView.precomputed[aggregateKey({...scope,average:average as 'geo'|'mean'},metric)].revision===expectedRevision))))return;
 const engines=[...slots].filter(([,id])=>!scope.hide[id]&&!!source.hosts[scope.machine].configurations[id]).map(([engine])=>engine);
 const query=new URLSearchParams({platform:target.platforms[0],...(target.platforms.length>1?{platforms:target.platforms.join(',')}:{}),...(metrics.length===1?{metric:metrics[0]}:{metrics:metrics.join(',')}),weighting:scope.weighting,cohort:scope.cohortMode||'shared',average:metrics.length>1?'both':scope.average||'geo',engines:engines.join(','),baseline:source.configurations[scope.baseline]||trackId(scope.baseline)||''});
 let results:CompactAggregate[]=[];
 for(let attempt=0;;attempt++){
  try{if(metrics.length===1)results=[await get<CompactAggregate>('/api/aggregates?'+query,signal||new AbortController().signal)];else results=(await get<{items:CompactAggregate[]}>('/api/aggregates?'+query,signal||new AbortController().signal)).items;break}
  catch(error){if((error as {status?:number}).status!==409||attempt>=2)throw error;signal?.throwIfAborted()}
 }
 if(signal?.aborted)return;
 if(expectedRevision&&results.some(r=>r.revision!==expectedRevision))throw Object.assign(Error('Dataset changed while preparing averages'),{changed:true});
 const reportView=preparedView||datasetView.current;
 for(const result of results){const key=aggregateKey({...scope,average:result.average||scope.average},result.metric);apiView.precomputed[key]=result;delete apiView.aggregateErrors[key];
  for(const card of result.cards){const report=(card.latestCreated||'')+'|'+card.engine;if(card.latestCreated&&!reportView.reports[report])reportView.reports[report]={runId:report,created:card.latestCreated,evidence:'',sha256:'',options:{},codeRecords:[],configurations:[card.engine],host:scope.machine}}
 }
 const keys=Object.keys(apiView.precomputed);while(keys.length>64)delete apiView.precomputed[keys.shift()!];
}

export function trackId(id:CfgId){return datasetView.current.configurations[id]}
export function resetPages(){apiView.cursors=[''];apiView.pageIndex=0}
export function currentClient():SiteDataset|null{return null}
export function closeSite(){abort?.abort();historyAbort?.abort();comparisonAbort?.abort();reportAbort?.abort();compactClient.close();compactClient=new CompactClient();apiView.baked=false;apiView.serverAggregates=false;apiView.ready=false}
