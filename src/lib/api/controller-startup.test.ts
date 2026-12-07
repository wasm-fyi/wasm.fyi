import {afterEach, expect, it, vi} from 'vitest';
vi.unmock('../view-data');
afterEach(() => {vi.unstubAllGlobals(); vi.resetModules()});
it('publishes compact homepage metadata and reconnects after layout teardown', async () => {
 const platform={id:'apple',cpu:'Apple M4 Max',os:'darwin',arch:'arm64',cores:16,kernel:'test',memoryBytes:68719476736,latestRevision:'latest',latestTimingSamples:25,allTimingSamples:50};
 const request=vi.fn(async(path:string) => Response.json(path==='/api/summary' ? {revision:'r',platforms:[platform]} : {revision:'r',platform:'apple',metric:'steady',workloads:['applications/test'],participants:['wago'],cards:[{engine:'wago',version:'v1',backend:'railshot',value:1000,ratio:1,count:1,latestCreated:'2026-10-10T00:00:00Z'}]}));
 vi.stubGlobal('fetch',request);vi.stubGlobal('location',{pathname:'/'});
 const {ui}=await import('../state.svelte');ui.machine='m2';
 const {connectSite,apiView,closeSite}=await import('./controller.svelte');
 const {datasetView}=await import('./view.svelte');
 await connectSite();
 expect(apiView.error).toBe('');expect(apiView.ready).toBe(true);
 expect(datasetView.current.statistics.machines).toBe(1);
 expect(datasetView.current.statistics.allTimingSamples).toBe(50);
 expect(datasetView.current.hosts.m2.label).toContain('Apple');
 closeSite();
 await connectSite();
 expect(apiView.error).toBe('');expect(apiView.ready).toBe(true);
 closeSite();
});
it('keeps PR snapshots separate from main and ARM64 branch and accepts their initial URL filter', async () => {
 const versions=['cea8f83f101fbdd0fcad634e9c7faad0377b676e','bcc3a019e350c5ae61787c43139c4f44597ad37e','fb66ce0f7235065333b31cb5594f9b84a155561d'];
 const engines=['wago-main-snapshot','wago-arm64-branch','wago-pr906'];
 const platform={id:'apple',cpu:'Apple M4 Max',os:'darwin',arch:'arm64',cores:16,kernel:'test',memoryBytes:68719476736,latestRevision:'latest'};
 vi.stubGlobal('location',{pathname:'/benchmarks/',href:'http://localhost/benchmarks/?m=m2&rt=engine%3Awago-pr906%2Cengine%3Awago-main-snapshot'});
 vi.stubGlobal('fetch',async(path:string)=>{
  const url=new URL(path,'http://localhost');
  if(url.pathname==='/api/summary')return Response.json({revision:'r',platforms:[platform]});
  if(url.pathname==='/api/table')return Response.json({schema:3,revision:'r',platform:'apple',phase:'*',total:3,nextOffset:null,contracts:[{workload:'applications/test',wasm:'test.wasm',artifactSha256:'a',contractSha256:'c'}],configurations:engines.map((engine,i)=>({engine,version:versions[i],backend:'railshot'})),sources:versions.map((revision,i)=>({repository:'wago-org/wago',revision,ref:engines[i],kind:'snapshot',asOf:'2026-10-11'})),sampling:[null],capturedAt:['2026-10-11'],rows:engines.map((_,i)=>[i+1,0,i,i,0,1000,null,null,'ok','not-measured','not-measured',null,5,0,null,'steady'])});
  return Response.json({revision:'r',platform:'apple',metric:'steady',workloads:[],participants:engines,cards:[],items:[],lanes:[],weeks:[]});
 });
 const {ui}=await import('../state.svelte');
 ui.loadFromUrl(new URL('http://localhost/benchmarks/?m=m2&rt=engine%3Awago-pr906%2Cengine%3Awago-main-snapshot'),'/benchmarks');
 expect(ui.hide['engine:wago-pr906']).toBe(false);
 const {connectSite,closeSite,apiView}=await import('./controller.svelte');
 const {datasetView}=await import('./view.svelte');
 await connectSite();
 expect(apiView.error).toBe('');
 for(const [i,engine] of engines.entries())expect(datasetView.current.hosts.m2.configurations[`engine:${engine}`]?.version).toBe(versions[i]);
 expect(datasetView.current.configurations['engine:wago-pr906']).toBe('wago-pr906');
 expect(ui.hide['engine:wago-pr906']).toBe(false);
 expect(ui.hide['engine:wago-arm64-branch']).toBe(true);
 closeSite();
});
it('loads all phases through one request and reuses metadata on immediate reconnect',async()=>{
 const request=vi.fn(async(path:string)=>path==='/api/summary'?Response.json({revision:'r',platforms:[{id:'apple',cpu:'Apple M4 Max',os:'darwin',arch:'arm64',cores:16,kernel:'test',latestRevision:'r'}]}):Response.json({schema:3,revision:'r',platform:'apple',phase:'*',total:4,nextOffset:null,contracts:[{workload:'applications/test',wasm:'test.wasm',artifactSha256:'a',contractSha256:'c'}],configurations:[{engine:'wago',version:'1',backend:'railshot'}],sources:[null],sampling:[null],capturedAt:['date'],rows:['compile','instantiate','first-call','steady'].map((phase,i)=>[i+1,0,0,0,0,1000,null,null,'ok','not-measured','not-measured',null,5,0,null,phase])}));
 vi.stubGlobal('fetch',request);vi.stubGlobal('location',{pathname:'/benchmarks/',href:'http://localhost/benchmarks/?m=m2'});
 const {ui}=await import('../state.svelte');ui.machine='m2';
 const {connectSite,closeSite,apiView}=await import('./controller.svelte');const {datasetView}=await import('./view.svelte');
 await connectSite();await connectSite();
 expect(apiView.error).toBe('');
 const paths=request.mock.calls.map(([path])=>path);
 expect(paths.filter(p=>p==='/api/summary')).toHaveLength(1);
 expect(paths.filter(p=>p.startsWith('/api/table?'))).toHaveLength(1);
 expect(paths.some(p=>p.startsWith('/api/matrix?'))).toBe(false);
 for(const phase of ['compile','inst','first','steady'])expect(datasetView.current.hosts.m2.snapshots.s1[`applications/test|G|${phase}`]).toMatchObject({st:'ok',v:0.001});
 closeSite();
});
it('loads additional phases once and preserves existing timings',async()=>{
 const request=vi.fn(async(path:string)=>{
  if(path==='/api/summary')return Response.json({revision:'phase-cache',platforms:[{id:'apple',cpu:'Apple M4 Max',os:'darwin',arch:'arm64',cores:16,kernel:'test',latestRevision:'phase-cache'}]});
  const url=new URL(path,'http://localhost');
  if(url.pathname==='/api/aggregates')return Response.json({items:[]});
  const selected=(url.searchParams.get('phases')||'compile,instantiate,first-call,steady').split(',');
  return Response.json({schema:4,revision:'phase-cache',dataRevision:'phase-cache',platform:'apple',phase:'*',total:selected.length,nextOffset:null,contracts:[{workload:'applications/test',wasm:'test.wasm',artifactSha256:'a',contractSha256:'c'}],configurations:[{engine:'wago',version:'1',backend:'railshot'}],sources:[null],sampling:[null],codeKinds:['native-image'],capturedAt:['date'],rows:selected.map((phase,i)=>[phase==='steady'?100:i+1,0,0,0,0,['compile','instantiate','first-call','steady'].indexOf(phase),phase==='steady'?2000:1000,null,phase==='steady'?128:64,65,0,5,null])});
 });
 vi.stubGlobal('fetch',request);vi.stubGlobal('location',{pathname:'/benchmarks/',href:'http://localhost/benchmarks/?m=m2'});
 const {ui}=await import('../state.svelte');ui.machine='m2';ui.metric='steady';
 const {connectSite,closeSite,apiView}=await import('./controller.svelte');const {datasetView}=await import('./view.svelte');
 await connectSite();expect(apiView.error).toBe('');
 expect(datasetView.current.hosts.m2.snapshots.s1['applications/test|G|inst']).toBeUndefined();
 ui.metric='inst';await connectSite();expect(apiView.error).toBe('');
 expect(datasetView.current.hosts.m2.snapshots.s1['applications/test|G|inst']).toMatchObject({st:'ok',v:0.001});
 expect(datasetView.current.hosts.m2.snapshots.s1['applications/test|G|steady']).toMatchObject({st:'ok',v:0.002});
 expect(datasetView.current.hosts.m2.snapshots.s1['applications/test|G|code']).toBeUndefined();
 const calls=request.mock.calls.filter(([path])=>path.startsWith('/api/table?'));
 expect(calls).toHaveLength(2);expect(new URL(calls[1][0],'http://localhost').searchParams.get('phases')).toBe('instantiate');expect(calls[1][0]).toContain('delta=1');
 ui.metric='steady';await connectSite();ui.metric='inst';await connectSite();
 expect(request.mock.calls.filter(([path])=>path.startsWith('/api/table?'))).toHaveLength(2);
 closeSite();
});
it('restarts phase loading atomically when the dataset changes between requests',async()=>{
 let revision='r1';
 const request=vi.fn(async(path:string)=>{
  if(path==='/api/summary')return Response.json({revision,platforms:[{id:'apple',cpu:'Apple M4 Max',os:'darwin',arch:'arm64',cores:16,kernel:'test',latestRevision:revision}]});
  const url=new URL(path,'http://localhost');
  if(url.pathname==='/api/aggregates')return Response.json({items:[]});
  if(url.searchParams.has('delta'))revision='r2';
  const phases=(url.searchParams.get('phases')||'steady').split(',');
  return Response.json({schema:3,revision,dataRevision:revision,platform:'apple',phase:'*',total:phases.length,nextOffset:null,contracts:[{workload:'applications/test',wasm:'test.wasm',artifactSha256:'a',contractSha256:'c'}],configurations:[{engine:'wago',version:revision,backend:'railshot'}],sources:[null],sampling:[null],capturedAt:['date'],rows:phases.map((phase,i)=>[i+1,0,0,0,0,revision==='r1'?1000:2000,null,null,'ok','not-measured','not-measured',null,5,0,null,phase])});
 });
 vi.stubGlobal('fetch',request);vi.stubGlobal('location',{pathname:'/benchmarks/',href:'http://localhost/benchmarks/?m=m2'});
 const {ui}=await import('../state.svelte');ui.machine='m2';ui.metric='steady';
 const {connectSite,closeSite,apiView}=await import('./controller.svelte');const {datasetView}=await import('./view.svelte');
 await connectSite();expect(apiView.error).toBe('');
 expect(datasetView.current.hosts.m2.snapshots.s1['applications/test|G|steady']).toMatchObject({v:0.001});
 ui.metric='inst';await connectSite();expect(apiView.error).toBe('');
 for(const metric of ['compile','inst','steady'])expect(datasetView.current.hosts.m2.snapshots.s1[`applications/test|G|${metric}`]).toMatchObject({v:0.002});
 expect(datasetView.current.hosts.m2.configurations.G?.version).toBe('r2');
 expect(request.mock.calls.filter(([path])=>path==='/api/summary')).toHaveLength(2);
 closeSite();
});
it('requests one merged history for both Hub kernel environments',async()=>{
 const current={id:'current',cpu:'AMD Ryzen 7 7800X3D',os:'linux',arch:'amd64',cores:8,kernel:'new',capturedAt:'2026-10-15T20:00:00Z',latestRevision:'new',historyRevision:'new-history',memoryBytes:32710213632};
 const old={...current,id:'old',kernel:'old',capturedAt:'2026-10-12T20:00:00Z',memoryBytes:32710246400,latestRevision:'old',historyRevision:'old-history'};
 const request=vi.fn(async(path:string)=>{
  const url=new URL(path,'http://localhost');
  if(url.pathname==='/api/summary')return Response.json({revision:'r',platforms:[old,current]});
  if(url.pathname==='/api/history/summary')return Response.json({revision:'merged',platform:'current',metric:'exec',workloads:[],items:[]});
  return Response.json({revision:'r',platform:'current',metric:'steady',workloads:[],participants:['wago'],cards:[{engine:'wago',version:'beta.13',backend:'railshot',value:1,count:1}]});
 });
 vi.stubGlobal('fetch',request);vi.stubGlobal('location',{pathname:'/history/'});
 const {ui}=await import('../state.svelte');ui.machine='m1';
 const {connectSite,loadHistory,closeSite,apiView}=await import('./controller.svelte');
 await connectSite();await loadHistory({...ui.scope,machine:'m1',metric:'steady',snapshot:ui.snap},'exec');
 expect(apiView.error).toBe('');
 const history=request.mock.calls.filter(([path])=>path.startsWith('/api/history/summary?'));
 expect(history).toHaveLength(1);
 const query=new URL(history[0][0],'http://localhost').searchParams;
 expect(query.get('platform')).toBe('current');expect(query.get('platforms')).toBe('current,old');
 expect(request.mock.calls.some(([path])=>path.startsWith('/api/table?'))).toBe(false);
 closeSite();
});

it('gives Wago Go and TinyGo separate benchmark cells and a hollow TinyGo marker', async () => {
 const engines=['wago','wago-go','wago-tinygo'];
 const backends=['railshot','railshot-go','railshot-tinygo'];
 const platform={id:'apple',cpu:'Apple M4 Max',os:'darwin',arch:'arm64',cores:16,kernel:'test',latestRevision:'r'};
 vi.stubGlobal('location',{pathname:'/benchmarks/',href:'http://localhost/benchmarks/?m=m2'});
 vi.stubGlobal('fetch',async(path:string)=>{
  const url=new URL(path,'http://localhost');
  if(url.pathname==='/api/summary')return Response.json({revision:'r',platforms:[platform]});
  if(url.pathname==='/api/table')return Response.json({
   schema:4,revision:'r',dataRevision:'r',platform:'apple',phase:'*',total:3,nextOffset:null,
   contracts:[{workload:'applications/test',wasm:'test.wasm',artifactSha256:'a',contractSha256:'c'}],
   configurations:engines.map((engine,i)=>({engine,version:'1',backend:backends[i]})),
   sources:[null],sampling:[null],codeKinds:['native-image'],capturedAt:['date'],
   rows:engines.map((_,i)=>[i+1,0,i,0,0,3,1000*(i+1),null,null,65,0,5,null]),
  });
  return Response.json({items:[]});
 });
 const {ui}=await import('../state.svelte');ui.machine='m2';ui.metric='steady';
 const {connectSite,closeSite,apiView}=await import('./controller.svelte');
 const {datasetView}=await import('./view.svelte');
 const {CB}=await import('../data/runtimes');
 await connectSite();
 expect(apiView.error).toBe('');
 const host=datasetView.current.hosts.m2;
 expect(host.configurations.G).toBeUndefined();
 expect(host.configurations['engine:wago-go']?.backend).toBe('railshot-go');
 expect(host.configurations['engine:wago-tinygo']?.backend).toBe('railshot-tinygo');
 expect(host.snapshots.s1['applications/test|engine:wago-go|steady']).toMatchObject({st:'ok',v:0.002});
 expect(host.snapshots.s1['applications/test|engine:wago-tinygo|steady']).toMatchObject({st:'ok',v:0.003});
 expect(CB['engine:wago-go']).toMatchObject({rt:'wago',be:'go',col:'var(--rt-wago)',hollow:false});
 expect(CB['engine:wago-tinygo']).toMatchObject({rt:'wago',be:'tinygo',col:'var(--rt-wago)',hollow:true});
 closeSite();
});

it.each([
 ['wasmtime', 'wasmtime-winch'],
 ['wasmer-singlepass', 'wasmer-cranelift', 'wasmer-llvm'],
 ['wazero', 'wazero-interpreter'],
 ['wamr', 'wamr-fast-jit', 'wamr-llvm-jit'],
 ['wasmedge', 'wasmedge-jit'],
 ['chicory', 'chicory-jit'],
 ['endive-interpreter', 'endive-jit'],
 ['wizard-v3-int', 'wizard-fast-int', 'wizard-spc'],
 ['zwasm-interpreter', 'zwasm-jit'],
 ['libwasm', 'libwasm-jit'],
])('uses one runtime color and distinct backend patterns for %s', async (...engines) => {
 await import('./controller.svelte');
 const {CB}=await import('../data/runtimes');
 const {engineMarker,markerDash}=await import('../data/engine-marker');
 const configs=engines.map(engine=>{
  const {runtime,color,pattern}=engineMarker(engine);
  const config=Object.values(CB).find(c=>c.rt===runtime&&c.col===color&&(c.pattern??(c.hollow?'hollow':'solid'))===pattern);
  expect(config,engine).toBeDefined();
  return config!;
 });
 expect(new Set(configs.map(c=>c.rt)).size).toBe(1);
 expect(new Set(configs.map(c=>c.col)).size).toBe(1);
 expect(new Set(configs.map(markerDash)).size).toBe(engines.length);
});
