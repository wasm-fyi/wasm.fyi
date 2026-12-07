import {describe,it,expect} from 'vitest';
import {carryLatestAvailable,historyFactor,scaledChange,type HistoricalChange,type HistoricalLane,type HistoricalSummary} from './compact-history';
import {CompactClient} from './compact-client';

describe('compact historical comparisons',()=>{
 const change:HistoricalChange={engine:'runtime',fromDate:'2026-09-06',toDate:'2026-09-13',before:1e6,after:2e6,ratio:2,count:7,reference:9,reused:false};
 it('preserves matched-cohort ratios and counts while converting display units',()=>{
  expect(scaledChange(change,'exec')).toEqual({before:1,after:2,ratio:2,count:7,reused:false});
  expect(historyFactor('mem')).toBe(1024**2);
  expect(historyFactor('cov')).toBe(1);
 });
 it('keeps missing comparisons unavailable rather than inventing a delta',()=>{
  expect(scaledChange({...change,before:null},'exec')).toBeNull();
  expect(scaledChange({...change,ratio:null},'exec')).toBeNull();
 });
 it('coalesces history requests and reuses completed summaries without another fetch',async()=>{
  let calls=0;
  const client=new CompactClient(async()=>{calls++;return new Response(JSON.stringify({revision:'fixture',items:[]}),{headers:{ETag:'fixture'}})});
  const path='/api/history/summary?platform=fixture&metric=exec';
  const abort=new AbortController();
  const [a,b]=await Promise.all([client.load(path,abort.signal),client.load(path,abort.signal)]);
  expect(a).toEqual(b);expect(calls).toBe(1);
  await client.load(path,abort.signal);expect(calls).toBe(1);
  client.close();
 });
});

describe('latest available history',()=>{
 const lane=(engine:string,value:number|null):HistoricalLane=>({engine,value,count:value==null?0:3,reference:3,version:'1',backend:'jit',latestCreated:'',fingerprint:''});
 const summary=(items:{date:string;lanes:HistoricalLane[]}[]):HistoricalSummary=>({revision:'r',platform:'p',metric:'exec',workloads:['a','b','c'],items});
 it('repeats an engine\'s last measurement at later dates of an unfinished campaign',()=>{
  const out=carryLatestAvailable(summary([{date:'2026-11-01',lanes:[lane('a',1),lane('b',2)]},{date:'2026-11-08',lanes:[lane('a',null),lane('b',3)]},{date:'2026-11-16',lanes:[lane('b',4)]}]));
  expect(out.items[1].lanes.map(l=>[l.engine,l.value,l.carried])).toEqual([['a',1,'2026-11-01'],['b',3,undefined]]);
  expect(out.items[2].lanes.map(l=>[l.engine,l.value,l.carried])).toEqual([['b',4,undefined],['a',1,'2026-11-01']]);
 });
 it('keeps interior gaps and complete series unchanged',()=>{
  const items=[{date:'1',lanes:[lane('a',1)]},{date:'2',lanes:[lane('a',null)]},{date:'3',lanes:[lane('a',2)]}];
  expect(carryLatestAvailable(summary(items)).items).toBe(items);
 });
});
