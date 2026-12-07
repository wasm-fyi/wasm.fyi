import {leastCoveredReference} from './comparison-policy';
import type {Result,PlatformChoice,BenchmarkPage} from './api/benchmark-types';
export type LatencyPhase=Result['phase'];
export type LatencyRow=Result;
export type LatencyPlatform=PlatformChoice;
export type LatencyPage=BenchmarkPage;

export const engineVersionKey=(row:Pick<LatencyRow,'engine'|'version'|'backend'> & Partial<Pick<LatencyRow,'source'>>)=>{
 const source=row.source,revision=source?.revision.match(/^[a-f0-9]{40}(?=\/|$)/i)?.[0]||source?.revision||'';
 // Failed captures can only report fallback producer labels. A pinned source
 // identifies the complete snapshot, including those failures.
 if(source&&(source.kind!=='current'||/^[a-f0-9]{40}(?:\/|$)/i.test(source.revision)))return JSON.stringify([row.engine,source.repository,revision,source.asOf]);
 return JSON.stringify([row.engine,row.version,row.backend,revision,source?.asOf||'']);
};
// Preserve the producer's nanosecond ordering when timestamps share a millisecond.
const captureTimeCompare=(a:string,b:string)=>Date.parse(a)-Date.parse(b)||Number((a.match(/\.(\d+)(?:Z|[+-]\d{2}:\d{2})$/)?.[1]||'').slice(3,9).padEnd(6,'0'))-Number((b.match(/\.(\d+)(?:Z|[+-]\d{2}:\d{2})$/)?.[1]||'').slice(3,9).padEnd(6,'0'));
export function engineVersions(rows:LatencyRow[]) {
 const engines=new Map<string,Map<string,{key:string;version:string;backend:string;capturedAt:string;qualified:boolean}>>();
 for(const row of rows){const key=engineVersionKey(row);if(!engines.has(row.engine))engines.set(row.engine,new Map());const configs=engines.get(row.engine)!;const current=configs.get(key);if(!current||captureTimeCompare(row.source?.asOf||row.capturedAt,current.capturedAt)>0||(row.engine==='v8'&&row.backend==='turboshaft'&&current.backend!=='turboshaft'&&captureTimeCompare(row.source?.asOf||row.capturedAt,current.capturedAt)===0))configs.set(key,{key,version:row.version,backend:row.backend,capturedAt:row.source?.asOf||row.capturedAt,qualified:!!row.source&&(row.source.kind!=='current'||/^[a-f0-9]{40}(?:\/|$)/i.test(row.source.revision))})}
 return new Map([...engines].map(([id,configs])=>[id,[...configs.values()].sort((a,b)=>Number(b.qualified)-Number(a.qualified)||captureTimeCompare(b.capturedAt,a.capturedAt)||a.key.localeCompare(b.key))]));
}
/**
 * One engine version per engine: the selected one, else the newest. With
 * `fallback`, a cell that version has not measured yet keeps the most recent
 * earlier version's measurement, so a half-finished campaign never hides results.
 */
export function selectEngineVersions(rows:LatencyRow[],selected:Record<string,string>={},fallback=false) {
 const versions=engineVersions(rows),chosen=new Map([...versions].map(([id,configs])=>[id,configs.find(c=>c.key===selected[id])?.key||configs[0].key]));
 let picked:LatencyRow[];
 if(!fallback)picked=rows.filter(row=>engineVersionKey(row)===chosen.get(row.engine));
 else{
  const rank=new Map([...versions].flatMap(([,configs])=>configs.map((c,i)=>[c.key,i] as const)));
  const ranks=rows.map(row=>rank.get(engineVersionKey(row))??Infinity),best=new Map<string,number>();
  rows.forEach((row,i)=>{const cell=JSON.stringify([row.engine,row.workload,row.phase]);if(!(ranks[i]>=(best.get(cell)??Infinity)))best.set(cell,ranks[i])});
  picked=rows.filter((row,i)=>ranks[i]===best.get(JSON.stringify([row.engine,row.workload,row.phase])));
 }
 // A corrected compiler identity can preserve the original source/date and
 // sample timestamps. Keep its measurements separate from the retained legacy
 // optimizer rows, regardless of transport order. Unknown failed labels remain
 // visible where no corrected cell exists.
 const turboshaft=picked.filter(row=>row.engine==='v8'&&row.backend==='turboshaft');
 if(!turboshaft.length)return picked;
 const correctedCells=new Set(turboshaft.map(row=>JSON.stringify([row.workload,row.phase])));
 return picked.filter(row=>row.engine!=='v8'||row.backend==='turboshaft'||(row.backend!=='optimizing-only'&&!correctedCells.has(JSON.stringify([row.workload,row.phase]))));
}

// A physical host may acquire a new platform identity after a kernel or memory
// change. Merge those identities for coverage, but never let an older identity
// replace a cell already measured on the preferred (newest) identity. Cells the
// newest engine version has not measured yet keep their latest earlier value.
export function selectPlatformEngineVersions<T extends LatencyRow&{platformId?:string}>(rows:T[],platforms:string[]):T[] {
 const priority=new Map(platforms.map((id,index)=>[id,index]));
 const cells=new Map<string,T>();
 for(const row of selectEngineVersions(rows,{},true) as T[]){
  const key=JSON.stringify([row.engine,row.workload,row.phase]);
  const current=cells.get(key);
  if(!current||(priority.get(row.platformId||'')??platforms.length)<(priority.get(current.platformId||'')??platforms.length))cells.set(key,row);
 }
 return [...cells.values()];
}

export function latencyAverages(rows:LatencyRow[],engines:string[],mode:'shared'|'per-engine') {
 const cells=new Map<string,Map<string,LatencyRow>>();
 for(const row of selectEngineVersions(rows)) {
  if(!engines.includes(row.engine)||row.latencyStatus!=='ok'||row.latencyNs==null||!Number.isFinite(row.latencyNs)||row.latencyNs<=0)continue;
  const key=row.workload+'|'+(row.contractSha256||row.artifactSha256);
  if(!cells.has(key))cells.set(key,new Map());
  cells.get(key)!.set(row.engine,row);
 }
 const reference=mode==='shared'?leastCoveredReference([...cells.values()],engines,(row,engine)=>row.has(engine)):[...cells.values()];
 return engines.map(engine=>{
  const values=reference.flatMap(c=>c.has(engine)?[c.get(engine)!.latencyNs!]:[]);
  if(mode==='shared'&&values.length!==reference.length)return {engine,count:values.length,value:null};
  return {engine,count:values.length,value:values.length?Math.exp(values.reduce((sum,v)=>sum+Math.log(v),0)/values.length):null};
 });
}
