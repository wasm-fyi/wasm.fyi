import {describe,it,expect,vi} from 'vitest';
const mockViewData = vi.hoisted(() => ({
 hosts:{m1:{configurations:{G:{}}},m2:{configurations:{}},m3:{configurations:{}}},
 history:{m1:{points:[{date:'2026-01-01'},{date:'2026-01-08'},{date:'2026-01-15'}]},m2:{points:[]},m3:{points:[]}}
}));
vi.mock('./view-data',()=>({viewData:mockViewData}));
vi.mock('./data/runtimes',()=>({CFG:[{id:'G',rt:'wago'}],execOf:()=> 'compiler',langOf:()=> 'Go',platformOf:()=> 'Go'}));
vi.mock('./data/snapshot',()=>({SNAPS:[]}));
vi.mock('./api/view.svelte',()=>({datasetView:{revision:''}}));
import {ui} from './state.svelte';
describe('engine filters before data loads',()=>{
 it('defaults to shared workloads and geometric mean on every comparison route',()=>{
  expect(ui.cohortMode).toBe('shared');expect(ui.average).toBe('geo');
  for(const route of ['/benchmarks','/features','/history']){
   ui.loadFromUrl(new URL(`http://localhost${route}/`),route);
   expect(ui.cohortMode).toBe('shared');expect(ui.average).toBe('geo');
   const query=new URLSearchParams(ui.toSearch(route));
   expect(query.has('cohort')).toBe(false);expect(query.has('avg')).toBe(false);
  }
 });
 it('preserves explicit per-engine and arithmetic mean selections',()=>{
  ui.loadFromUrl(new URL('http://localhost/benchmarks/?cohort=per-engine&avg=mean'),'/benchmarks');
  const query=new URLSearchParams(ui.toSearch('/benchmarks'));
  expect(query.get('cohort')).toBe('per-engine');expect(query.get('avg')).toBe('mean');
 });
 it('round-trips a dynamically loaded compiler in the shared feature comparison',()=>{
  ui.loadFromUrl(new URL('http://localhost/features/?cohort=shared&avg=mean&m=m2&rt=G%2Cengine%3Aw2c2-gcc&view=perf'),'/features');
  const query=new URLSearchParams(ui.toSearch('/features'));
  expect(query.get('rt')).toBe('G,engine:w2c2-gcc');
  expect(ui.cohortMode).toBe('shared');expect(query.has('cohort')).toBe(false);expect(query.get('avg')).toBe('mean');
 });
 it('round-trips runtime filter rules and rejects invalid URL values',()=>{
  const filter={name:'wago, llvm',rules:[{metric:'steady',top:10,limit:0.5},{metric:'pass',top:100,limit:95}]};
  const url=new URL('http://localhost/benchmarks/');url.searchParams.set('filter',JSON.stringify(filter));
  ui.loadFromUrl(url,'/benchmarks');
  expect(ui.runtimeFilters).toEqual(filter);
  expect(JSON.parse(new URLSearchParams(ui.toSearch('/features')).get('filter')!)).toEqual(filter);
  url.searchParams.set('filter','{"name":"","rules":[{"metric":"bad","top":10,"limit":null}]}');
  ui.loadFromUrl(url,'/benchmarks');expect(ui.runtimeFilters).toEqual({name:'',rules:[]});
 });

});
describe('pass-rate floor per comparison',()=>{
 it('requires every workload on benchmarks but any feature-test pass rate on features',()=>{
  ui.loadFromUrl(new URL('http://localhost/benchmarks/'),'/benchmarks');expect(ui.passRate).toBe(100);
  ui.loadFromUrl(new URL('http://localhost/features/'),'/features');expect(ui.passRate).toBe(0);
  expect(new URLSearchParams(ui.toSearch('/features')).has('fpass')).toBe(false);
  ui.passRate=90;expect(ui.featurePassRate).toBe(90);expect(ui.mainPassRate).toBe(100);
  ui.loadFromUrl(new URL('http://localhost/benchmarks/'),'/benchmarks');expect(ui.passRate).toBe(100);
  ui.loadFromUrl(new URL('http://localhost/features/?fpass=95'),'/features');expect(ui.passRate).toBe(95);
 });
});
describe('machine identifier and default history end URL params',()=>{
 it('serializes machine as a human-readable identifier and accepts legacy aliases',()=>{
  ui.loadFromUrl(new URL('http://localhost/benchmarks/?m=apple-m4-max'),'/benchmarks');
  expect(ui.machine).toBe('m2');
  expect(new URLSearchParams(ui.toSearch('/benchmarks')).get('m')).toBe('apple-m4-max');

  ui.loadFromUrl(new URL('http://localhost/benchmarks/?m=ryzen-9-5950x'),'/benchmarks');
  expect(ui.machine).toBe('m1');
  expect(new URLSearchParams(ui.toSearch('/benchmarks')).get('m')).toBe('ryzen-9-5950x');

  ui.loadFromUrl(new URL('http://localhost/benchmarks/?m=m1'),'/benchmarks');
  expect(ui.machine).toBe('m1');
  expect(new URLSearchParams(ui.toSearch('/benchmarks')).get('m')).toBe('ryzen-9-5950x');

  ui.loadFromUrl(new URL('http://localhost/benchmarks/?m=ryzen-7-7800x3d'),'/benchmarks');
  expect(ui.machine).toBe('m3');
  expect(new URLSearchParams(ui.toSearch('/benchmarks')).get('m')).toBe('ryzen-7-7800x3d');
 });
 it('omits `to` when pointing at the latest week and keeps it only when narrowed',()=>{
  ui.loadFromUrl(new URL('http://localhost/benchmarks/?m=ryzen-9-5950x'),'/benchmarks');
  expect(ui.histTo).toBe(2);
  expect(new URLSearchParams(ui.toSearch('/benchmarks')).has('to')).toBe(false);
  expect(new URLSearchParams(ui.toSearch('/history')).has('to')).toBe(false);

  ui.histTo = 1;
  expect(new URLSearchParams(ui.toSearch('/history')).get('to')).toBe('1');
  expect(new URLSearchParams(ui.toSearch('/benchmarks')).get('to')).toBe('1');

  ui.histTo = 2;
  expect(new URLSearchParams(ui.toSearch('/history')).has('to')).toBe(false);
 });
});
