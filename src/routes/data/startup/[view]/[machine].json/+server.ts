import {json,error} from '@sveltejs/kit';
import {building} from '$app/environment';
import {env} from '$env/dynamic/private';
import {bakePageSeed} from '$lib/api/controller.svelte';
import {encodeBakedSeed} from '$lib/api/baked-codec';
import type {MachineId} from '$lib/data/types';
import type {RequestHandler} from './$types';
export const prerender='auto';
/** Pages that switch machines from a baked snapshot instead of the API. */
const VIEWS=['benchmarks','features','history'];
export const entries=async()=>{
 if(!env.WASMFYI_PRERENDER_API_ORIGIN)return [];
 let machines=['m1','m2'];
 try{
  const res=await fetch(`${env.WASMFYI_PRERENDER_API_ORIGIN}/api/summary`);
  if(res.ok){
   const summary=await res.json() as {platforms?:{machine:string}[]};
   const ids=[...new Set((summary.platforms??[]).map(p=>p.machine).filter(Boolean))];
   if(ids.length)machines=ids;
  }
 }catch{}
 return VIEWS.flatMap(view=>machines.map(machine=>({view,machine})));
};
export const GET:RequestHandler=async({params})=>{
 if(!(building||env.WASMFYI_STATIC_BAKER==='1')||!env.WASMFYI_PRERENDER_API_ORIGIN||!VIEWS.includes(params.view)||!['m1','m2','m3'].includes(params.machine))error(404);
 const seed=await bakePageSeed(env.WASMFYI_PRERENDER_API_ORIGIN,`/${params.view}/`,params.machine as MachineId);
 if(seed.machine!==params.machine)error(404,'Machine has no published results');
 return json(encodeBakedSeed(seed));
};
