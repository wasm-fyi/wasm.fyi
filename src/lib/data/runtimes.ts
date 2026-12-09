// Measured configurations and hosts use pinned report identities. The standalone
// registry remains descriptive; it is not a benchmark or conformance result.
import {shortVersion,versionIdentity} from '../version-identity';
import {datasetView} from '../api/view.svelte';
import {engineOrder} from '../engine-order.svelte';
import { viewData } from '../view-data';
import type { Cfg, CfgId, Machine, MachineId, Runtime } from './types';

export const runtimeRegistry: Runtime[] = [
  {id:'submilli',name:'Submilli',lang:'Rust',exec:['Interpreter'],tiers:'Stack interpreter',arch:['AMD64','ARM64'],wasi:'not measured',cm:'?',repo:'github.com/submilli/submilli-wasm',lic:'Apache-2.0',rel:'not collected',size:'not measured',embed:['Rust'],notes:[]},
  {"id":"endive","name":"Endive","lang":"Java","exec":["Interpreter","Compiler"],"tiers":"Interpreter \u00b7 JVM bytecode compiler","arch":["AMD64","ARM64"],"wasi":"not measured","cm":"?","repo":"github.com/bytecodealliance/endive","lic":"Apache-2.0 WITH LLVM-exception","rel":"not collected","size":"not measured","embed":["Java"],"notes":[]},
  {"id":"wazy","name":"Wazy","lang":"Go","exec":["Compiler"],"tiers":"Native compiler","arch":["AMD64","ARM64"],"wasi":"not measured","cm":"?","repo":"github.com/samyfodil/wazy","lic":"Apache-2.0","rel":"not collected","size":"not measured","embed":["Go"],"notes":[]},
  {"id":"chasm","name":"Chasm","lang":"Kotlin","exec":["Interpreter"],"tiers":"JVM interpreter","arch":["AMD64","ARM64"],"wasi":"not measured","cm":"?","repo":"github.com/CharlieTap/chasm","lic":"Apache-2.0","rel":"not collected","size":"not measured","embed":["Kotlin"],"notes":[]},
  {"id":"wizard","name":"Wizard","lang":"Virgil","exec":["Interpreter","JIT"],"tiers":"V3 interpreter \u00b7 fast interpreter \u00b7 SPC","arch":["AMD64","ARM64"],"wasi":"not measured","cm":"?","repo":"github.com/titzer/wizard-engine","lic":"Apache-2.0","rel":"not collected","size":"not measured","embed":["Virgil"],"notes":[]},
  {"id":"graalwasm","name":"GraalWasm","lang":"Java","exec":["JIT"],"tiers":"Truffle/Graal","arch":["AMD64","ARM64"],"wasi":"not measured","cm":"?","repo":"github.com/oracle/graal","lic":"UPL-1.0","rel":"not collected","size":"not measured","embed":["Java"],"notes":[]},
  {"id":"zwasm","name":"Zwasm","lang":"Zig","exec":["Interpreter","JIT","AOT"],"tiers":"Interpreter \u00b7 native JIT \u00b7 AOT","arch":["AMD64","ARM64"],"wasi":"not measured","cm":"?","repo":"github.com/zwasm/zwasm","lic":"MIT","rel":"not collected","size":"not measured","embed":["Zig"],"notes":[]},
  {id:'chicory',name:'Chicory',lang:'Java',exec:['Interpreter'],tiers:'Java interpreter',arch:['JVM targets'],wasi:'not measured',cm:'?',repo:'github.com/dylibso/chicory',lic:'Apache-2.0',rel:'not collected',size:'not measured',embed:['Java'],notes:[]},
  { id:'wasmedge',name:'WasmEdge',lang:'C++',exec:['Interpreter','JIT','AOT'],tiers:'Interpreter · LLVM JIT · LLVM AOT',arch:['x86-64','AArch64'],wasi:'0.1',cm:'?',repo:'github.com/WasmEdge/WasmEdge',lic:'Apache-2.0',rel:'not collected',size:'not measured',embed:['C','Rust','Go'],notes:['Interpreter and eager JIT are measured as separate configurations.'] },
  { id: 'wasmtime', name: 'Wasmtime', lang: 'Rust', exec: ['JIT', 'AOT'], tiers: 'Cranelift (optimizing) · Winch (baseline) · precompiled .cwasm', arch: ['x86-64', 'AArch64', 's390x', 'RISC-V 64'], wasi: '0.1 · 0.2', cm: 'y', repo: 'github.com/bytecodealliance/wasmtime', lic: 'Apache-2.0 WITH LLVM-exception', rel: '37.0.1', size: '9.4 MB', embed: ['Rust', 'C/C++', 'Python', '.NET', 'Go', 'Ruby'], cfg: ['A'], notes: ['Cranelift is shared with rustc_codegen_cranelift', 'Pooling allocator for high instance density', 'Fuel and epoch-based interruption', 'DRC and null collectors for WasmGC'] },
  { id: 'wasmer', name: 'Wasmer', lang: 'Rust', exec: ['JIT', 'AOT'], tiers: 'LLVM · Cranelift · Singlepass', arch: ['x86-64', 'AArch64', 'RISC-V 64'], wasi: '0.1 · WASIX', cm: 'n', repo: 'github.com/wasmerio/wasmer', lic: 'MIT', rel: '6.1.0', size: '11.8 MB', embed: ['Rust', 'C', 'Python', 'Go', 'JS', 'PHP'], cfg: ['D'], notes: ['Benchmarked here with the original Singlepass JIT backend.', 'WASIX extends WASI with sockets, threads and fork', 'Headless engine for precompiled artifacts'] },
  { id: 'wazero', name: 'wazero', lang: 'Go', exec: ['Interpreter', 'Compiler'], tiers: 'Wazevo compiler · interpreter', arch: ['x86-64', 'AArch64', 'any (interpreter)'], wasi: '0.1', cm: 'n', repo: 'github.com/tetratelabs/wazero', lic: 'Apache-2.0', rel: '1.9.0', size: '5.1 MB', embed: ['Go'], cfg: ['E'], notes: ['Zero dependencies, no cgo', 'The default runtime selects its compiler when supported by the host', 'Compiler and interpreter are measured as separate configurations'] },
  { id: 'wago', name: 'Wago', lang: 'Go', exec: ['JIT'], tiers: 'Railshot', arch: ['any (Go targets)'], wasi: '0.1', cm: 'n', repo: 'github.com/wago-org/wago', lic: 'MPL-2.0', rel: '0.4.2', size: '—', embed: ['Go'], cfg: ['G'], notes: ['Metadata pending maintainer confirmation'] },
  { id: 'v8', name: 'V8', lang: 'C++', exec: ['JIT'], tiers: 'Turboshaft (optimizing-only benchmark)', arch: ['x64', 'ARM64', 'IA-32', 'ARM', 'RISC-V', 's390x', 'PPC64', 'LoongArch'], wasi: 'Preview 1 via Node.js host', cm: 'n', repo: 'chromium.googlesource.org/v8/v8', lic: 'BSD-3-Clause', rel: '14.1', size: '≈30 MB (incl. JS)', embed: ['C++', 'Node.js', 'Deno', 'Chromium'], cfg: ['F'], engine: 0, notes: ['Benchmark uses pinned Node.js V8 Turboshaft with Liftoff, tier-up and lazy compilation disabled', 'WasmGC objects live on the JS heap', 'Compiled-module code caching', 'Node.js supplies a WASI Preview 1 host; this is embedding support, not a V8 engine feature', 'WASI command results are recorded per host and workload in the benchmark evidence'] },
  { id: 'spidermonkey', name: 'SpiderMonkey', lang: 'C++', exec: ['JIT'], tiers: 'Baseline → Ion (optimizing)', arch: ['x64', 'ARM64', 'x86', 'ARM', 'MIPS64', 'LoongArch', 'RISC-V 64'], wasi: '—', cm: 'n', repo: 'searchfox.org/mozilla-central', lic: 'MPL-2.0', rel: 'Firefox 143', size: '—', embed: ['C++', 'Firefox'], engine: 1, notes: ['Baseline compiler tuned for fast startup', 'Ion backend shared with JS'] },
  { id: 'jsc', name: 'JavaScriptCore', lang: 'C++', exec: ['Interpreter', 'JIT'], tiers: 'IPInt (in-place interpreter) → BBQ → OMG', arch: ['ARM64', 'x64'], wasi: '—', cm: 'n', repo: 'github.com/WebKit/WebKit', lic: 'LGPL-2.1 / BSD-2-Clause', rel: 'Safari 26', size: '—', embed: ['C', 'Swift / Obj-C', 'Safari', 'Bun'], engine: 2, notes: ['In-place interpreter skips a translation step', 'Three tiers with on-stack replacement'] },
  { id: 'wasmi', name: 'Wasmi', lang: 'Rust', exec: ['Interpreter'], tiers: 'Register-based interpreter · lazy translation', arch: ['any (Rust targets)', 'no_std'], wasi: '0.1', cm: 'n', repo: 'github.com/wasmi-labs/wasmi', lic: 'MIT OR Apache-2.0', rel: '0.51', size: '0.9 MB', embed: ['Rust', 'C'], notes: ['Designed for embedded and blockchain use', 'API mirrors Wasmtime', 'Lazy function translation for fast startup'] },
  { id: 'wamr', name: 'WAMR', lang: 'C', exec: ['Interpreter', 'JIT', 'AOT'], tiers: 'Classic + fast interpreter · Fast JIT · LLVM JIT · LLVM AOT', arch: ['x86-64', 'x86', 'AArch64', 'ARM', 'RISC-V', 'Xtensa', 'MIPS', 'ARC'], wasi: '0.1', cm: 'n', repo: 'github.com/bytecodealliance/wasm-micro-runtime', lic: 'Apache-2.0 WITH LLVM-exception', rel: '2.4', size: '≈85 KB (interp)', embed: ['C', 'Rust', 'Go', 'Python'], notes: ['Built for embedded and IoT targets', 'Footprint configurable per feature'] },
  { id: 'wasm3', name: 'wasm3', lang: 'C', exec: ['Interpreter'], tiers: 'Threaded-code interpreter', arch: ['any (C99)', 'microcontrollers'], wasi: '0.1 (partial)', cm: 'n', repo: 'github.com/wasm3/wasm3', lic: 'MIT', rel: '0.5.0', size: '≈65 KB', embed: ['C', 'Python', 'Rust', 'Go', 'Swift'], notes: ['Minimal-maintenance mode', 'Runs on microcontrollers'] },
];
runtimeRegistry.push(
  {id:'wavm',name:'WAVM',lang:'C++',exec:['JIT'],tiers:'LLVM JIT',arch:['x86-64','AArch64'],wasi:'not tested',cm:'?',repo:'github.com/WAVM/WAVM',lic:'BSD-3-Clause',rel:'nightly-2026-04-05-4e82bb9',size:'not measured',embed:['C','C++'],notes:['Official WAVM prerelease built from source and benchmarked on Apple M4 Max and AMD Ryzen 7 7800X3D.','LLVM 21.1.8 backend.']},
);
runtimeRegistry.push(
 {id:'wasm2c',name:'wasm2c',lang:'C++ / C',exec:['AOT'],tiers:'Wasm to C · GCC',arch:['x86-64','AArch64'],wasi:'not measured',cm:'n',repo:'github.com/WebAssembly/wabt',lic:'Apache-2.0',rel:'not collected',size:'not measured',embed:['C'],cfg:['T'],notes:['GCC configuration; compile is translation plus native compilation/linking.','Core scalar and vector contracts, with exact result/memory verification; compile peak RSS is max(transpiler, compiler/linker).']},
 {id:'w2c2',name:'w2c2',lang:'C',exec:['AOT'],tiers:'Wasm to C · GCC',arch:['x86-64','AArch64'],wasi:'not measured',cm:'n',repo:'github.com/turbolent/w2c2',lic:'MIT',rel:'not collected',size:'not measured',embed:['C'],cfg:['U'],notes:['GCC configuration; compile is translation plus native compilation/linking.','Core scalar and vector contracts, with exact result/memory verification; compile peak RSS is max(transpiler, compiler/linker).']}
);
runtimeRegistry.push(
 {id:'wasm2go',name:'wasm2go',lang:'Go',exec:['AOT'],tiers:'Wasm to Go · native Go compiler',arch:['x86-64','AArch64'],wasi:'not measured',cm:'?',repo:'github.com/ncruces/wasm2go',lic:'MIT',rel:'not collected',size:'not measured',embed:['Go'],notes:['Native compilation is included in compilation latency.']},
 {id:'libwasm',name:'LibWasm',lang:'Rust',exec:['Interpreter'],tiers:'In-place interpreter',arch:['x86-64','AArch64'],wasi:'not measured',cm:'?',repo:'github.com/LadybirdBrowser/ladybird',lic:'BSD-2-Clause',rel:'not collected',size:'not measured',embed:['Rust','C++'],notes:['Ladybird LibWasm with LIBWASM_JIT=off, identified by its exact source revision.']},
 {id:'libwasm-jit',name:'LibWasm',lang:'Rust',exec:['Interpreter','JIT'],tiers:'Hot-function optimizing JIT',arch:['x86-64','AArch64'],wasi:'not measured',cm:'?',repo:'github.com/LadybirdBrowser/ladybird',lic:'BSD-2-Clause',rel:'not collected',size:'not measured',embed:['Rust'],notes:['Normal LibWasm tiering (LIBWASM_JIT=on,threads=1). Compilation occurs after the default hotness threshold.']}
);
const runtimes = runtimeRegistry.filter(r=>['wasmtime','v8','wasmer','wazero','wavm','wago','wasm2c','w2c2'].includes(r.id));
const runtimesById: Record<string, Runtime> = Object.fromEntries(runtimes.map(r => [r.id, r]));
export const RTS: readonly Runtime[] = runtimes;
export const RTB: Readonly<Record<string, Runtime>> = runtimesById;
export const SA = ['wasmtime', 'wasmer', 'wazero', 'wago', 'wavm'];
const applicationCFG: Cfg[] = [
  { id: 'A', rt: 'wasmtime', ver: '37.0.1', be: 'cranelift', kind: 'optimizing JIT', col: 'var(--rt-wasmtime)', hollow: false },
  { id: 'D', rt: 'wasmer', ver: '6.1.0', be: 'singlepass-jit', kind: 'single-pass JIT', col: 'var(--rt-wasmer)', hollow: true },
  { id: 'E', rt: 'wazero', ver: '1.9.0', be: 'compiler', kind: 'Wazevo compiler', col: 'var(--rt-wazero)', hollow: false },
  { id: 'F', rt: 'v8', ver: 'not collected', be: 'turboshaft', kind: 'optimizing JIT', col: 'var(--rt-v8)', hollow: false },
  { id: 'G', rt: 'wago', ver: '0.4.2', be: 'go', kind: 'compiler', col: 'var(--rt-wago)', hollow: false, interp: false },
];

// The per-workload Benchmarks matrix includes each measured engine configuration.
// Aggregate leaderboards still use viewData.applicationConfigurations only.
const additionalCFG: Cfg[] = [{ id:'L',rt:'wavm',be:'llvm-jit',ver:'not collected',kind:'optimizing JIT',col:'#bf8bdf',hollow:false }];
const aotCFG: Cfg[] = [
 {id:'T',rt:'wasm2c',be:'GCC',ver:'not collected',kind:'C AOT · GCC',col:'var(--rt-wasm2c)',hollow:false},
 {id:'U',rt:'w2c2',be:'GCC',ver:'not collected',kind:'C AOT · GCC',col:'var(--rt-w2c2)',hollow:false}
];
const configurations: Cfg[] = [...applicationCFG,...additionalCFG,...aotCFG];
// Iterates in the reader's engine order when one is set; otherwise the array itself.
let orderedCache:{ids:readonly string[];length:number;generation:number;view:Cfg[]}|undefined;
function orderedConfigurations():Cfg[]{
  const ids=engineOrder.ids;
  if(!ids.length)return configurations;
  const generation=datasetView.generation;
  if(orderedCache&&orderedCache.ids===ids&&orderedCache.length===configurations.length&&orderedCache.generation===generation)return orderedCache.view;
  const rank=new Map(ids.map((id,i)=>[id,i]));
  const view=configurations.map((c,i)=>({c,i})).sort((a,b)=>(rank.get(a.c.id)??ids.length+a.i)-(rank.get(b.c.id)??ids.length+b.i)).map(x=>x.c);
  orderedCache={ids,length:configurations.length,generation,view};return view;
}
export const CFG: readonly Cfg[] = new Proxy(configurations,{get:(_target,key)=>{datasetView.generation;const target=orderedConfigurations();const value=Reflect.get(target,key);return typeof value==='function'?value.bind(target):value}});
export const FEATURE_CFG = CFG;
/** Alphanumeric order with letters before digits, so wasm2go follows wasmtime and w2c2 follows wizard. */
const alnum=(a:string,b:string)=>{
  const key=(s:string)=>[...s.toLowerCase()].map(ch=>/[0-9]/.test(ch)?'{'+ch:ch).join('');
  const x=key(a),y=key(b);return x<y?-1:x>y?1:0;
};
/** Keeps every engine list on the site in alphanumeric order: runtime name, then backend. */
export function sortCFG(){configurations.sort((a,b)=>alnum(a.rt,b.rt)||alnum(a.label??a.be??'',b.label??b.be??'')||a.id.localeCompare(b.id));}
sortCFG();
export const FEATURE_ENGINES = runtimeRegistry.map(r=>r.id);


for(const c of FEATURE_CFG) {
  const measured=viewData.hosts.m1.configurations[c.id] || viewData.hosts.m2.configurations[c.id];
  const released=[...viewData.featureVersions.m1,...viewData.featureVersions.m2].find(v=>v.id===viewData.configurations[c.id] && v.channel==='stable' && v.description.runtime_version===measured?.version);
  if(measured && (released || !/^[a-f0-9]{40}(?:\/|$)|nightly|snapshot|canary|0\.0\.0-prerelease/i.test(measured.version))){c.ver=shortVersion(released?.version || measured.version);c.be=['wasm2c','w2c2'].includes(c.rt)?'GCC':c.id==='R'?measured.backend+' + async':measured.backend;}
  if(c.id==='E'||c.id==='G'){c.interp=false;c.kind='JIT compiler';}
}
for(const runtime of RTS) {
  const c=FEATURE_CFG.find(c=>c.rt===runtime.id);
  if(c){runtime.rel=c.ver;runtime.size='not measured';}
  else {runtime.rel='not collected';runtime.size='not measured';}
  if(runtime.id==='wazero')runtime.notes=runtime.notes.filter(note=>!note.includes('interpreter mode'));
  if(runtime.id==='wago'){
    runtime.exec=['JIT'];runtime.tiers='Railshot';
    runtime.wasi='0.1 · 0.2 (plugin)';runtime.cm='y';
    runtime.repo='github.com/wago-org/wago';
    runtime.notes=[
      'Measured Railshot compiler configuration; exact source identity is recorded per report.',
      'WASI Preview 1 and WASI 0.2 are available through the experimental wago-org/wasi plugin.',
      'Component Model execution and Canonical ABI linking are available through wago-org/component-model; WASI Preview 2 selects this dependency.',
      'Core WASI command benchmarks use the provider configuration recorded in each report; official WASI and Component Model conformance is measured separately.'
    ];
  }
}
export const WF: Record<CfgId,number> = {A:1,B:1,C:1,D:1,E:1,F:1,G:1,H:1,I:1,J:1,K:1,L:1,M:1,N:1,O:1,P:1,Q:1,R:1,S:1,T:1,U:1};
export const MACH: Record<MachineId,Machine> = new Proxy({} as Record<MachineId,Machine>, {
 get:(_,id)=>{const h=viewData.hosts[id as MachineId];return h?{l:h.label,os:h.os,f:{},off:Object.fromEntries(FEATURE_CFG.filter(c=>!h.configurations[c.id]).map(c=>[c.id,'Configuration not collected on this host']))}:undefined},
 ownKeys:()=>Object.keys(viewData.hosts),getOwnPropertyDescriptor:()=>({enumerable:true,configurable:true})
});

const configurationsById = Object.fromEntries(configurations.map(c => [c.id, c])) as Record<CfgId, Cfg>;
export const CB: Readonly<Record<CfgId, Cfg>> = configurationsById;
/** Register once: tables, cards and runtime metadata share the same configuration. */
export function registerConfiguration(cfg: Cfg): Cfg {
  const previous = configurationsById[cfg.id];
  if (previous) return previous;
  const runtime = runtimeRegistry.find(r => r.id === cfg.rt);
  if (runtime && !runtimesById[runtime.id]) { runtimes.push(runtime); runtimesById[runtime.id] = runtime; }
  configurations.push(cfg);configurationsById[cfg.id] = cfg;sortCFG();
  return cfg;
}

export function configVersion(machine:MachineId,id:CfgId){
  const version=viewData.hosts[machine].configurations[id]?.version;
  return version?shortVersion(version):'not collected';
}

for(const c of CFG) {
 const displayBackend=c.be;
 c.label??=displayBackend;
 Object.defineProperty(c,'ver',{enumerable:true,configurable:true,get:()=>shortVersion((viewData.hosts.m1.configurations[c.id]||viewData.hosts.m2.configurations[c.id]||viewData.hosts.m3.configurations[c.id])?.version||'not collected')});
 Object.defineProperty(c,'be',{enumerable:true,configurable:true,get:()=>{const backend=(viewData.hosts.m1.configurations[c.id]||viewData.hosts.m2.configurations[c.id]||viewData.hosts.m3.configurations[c.id])?.backend;return ['wasm2c','w2c2'].includes(c.rt)?'GCC':backend||displayBackend}});
}

export function configIdentity(machine:MachineId,id:CfgId){const c=viewData.hosts[machine].configurations[id];return c?versionIdentity(c.version,c.source):{label:"not collected",url:null};}

/** Execution model for the scope filter. Backend names decide; configurations without one fall back to runtimes that only interpret (e.g. LibWasm). */
export type Exec = 'all' | 'compiler' | 'interpreter';
export const execOf = (c: Cfg): Exclude<Exec, 'all'> =>
	c.interp || /interp/i.test(c.label ?? c.be) || (!(c.label ?? c.be) && runtimeRegistry.find((r) => r.id === c.rt)?.exec.join() === 'Interpreter') ? 'interpreter' : 'compiler';

/** Implementation language of a runtime, for scope filter and profile cards. C and C++ form one group. */
const EXTRA_LANG: Record<string, string> = { submilli: 'Rust', stitch: 'Rust', tinywasm: 'Rust', 'wasm-zero': 'Rust', endive: 'Java', chasm: 'Kotlin', wazy: 'Go', wizard: 'Virgil', graalwasm: 'Java', zwasm: 'Zig' };
export const langOf = (c: Pick<Cfg, 'rt'>): string => {
	const lang = runtimeRegistry.find((r) => r.id === c.rt)?.lang ?? EXTRA_LANG[c.rt] ?? 'Other';
	return /^C(\+\+)?(\s*\/\s*C(\+\+)?)?$/.test(lang.replace(/\s+/g, '')) ? 'C/C++' : lang;
};

/** Ecosystem/platform bucket of a runtime, for the scope filter. */
export const PLATFORM_ORDER = ['JS', 'Systems', 'Go', 'JVM'] as const;
const JS_RUNTIMES = new Set(['v8', 'spidermonkey', 'jsc', 'javascriptcore']);
const GO_RUNTIMES = new Set(['wago', 'wazero', 'wazy', 'wasm2go']);
const JVM_RUNTIMES = new Set(['graalwasm', 'chicory', 'endive', 'chasm']);
export const platformOf = (c: Pick<Cfg, 'rt'>): string => {
	const k = c.rt.toLowerCase().replace(/\s+/g, '');
	if (JS_RUNTIMES.has(k) || JS_RUNTIMES.has(k.split('-')[0])) return 'JS';
	if (GO_RUNTIMES.has(k) || GO_RUNTIMES.has(k.split('-')[0])) return 'Go';
	if (JVM_RUNTIMES.has(k) || JVM_RUNTIMES.has(k.split('-')[0])) return 'JVM';
	return 'Systems';
};
