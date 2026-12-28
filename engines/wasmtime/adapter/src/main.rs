use serde::Deserialize;
use serde_json::{json, Value};
use std::collections::HashMap;
use std::io::{self, BufRead, Write};
use std::time::Instant;
use wasmtime::{Config, Engine, Instance, Linker, Module, OptLevel, Store, Strategy, Val};

#[derive(Deserialize)]
struct Request {
    op: String,
    path: Option<String>,
    module_id: Option<String>,
    instance_id: Option<String>,
    imports: Option<String>,
    export: Option<String>,
    #[serde(default)]
    args: Vec<u64>,
    #[serde(default)]
    samples: usize,
    #[serde(default)]
    warmup: usize,
    #[serde(default)]
    repeat: usize,
}

fn max_rss_bytes() -> u64 {
    unsafe {
        let mut ru: libc::rusage = std::mem::zeroed();
        if libc::getrusage(libc::RUSAGE_SELF, &mut ru) == 0 {
            #[cfg(target_os = "macos")]
            {
                return ru.ru_maxrss as u64;
            }
            #[cfg(not(target_os = "macos"))]
            {
                return (ru.ru_maxrss as u64) * 1024;
            }
        }
    }
    0
}

fn send(v: Value) {
    let mut out = io::stdout().lock();
    let _ = writeln!(out, "{}", v);
    let _ = out.flush();
}

fn main() {
    let mut backend = String::from("cranelift");
    for arg in std::env::args().skip(1) {
        if let Some(v) = arg.strip_prefix("--backend=") {
            backend = v.to_string();
        }
    }

    let mut config = Config::new();
    // Production-optimal safe settings: guard pages (4 GiB virtual reservation + 64 KiB guard),
    // signal-based traps, highest safe Cranelift speed optimization tier, serial compilation.
    config
        .cranelift_opt_level(OptLevel::Speed)
        .memory_reservation(4 * 1024 * 1024 * 1024)
        .memory_guard_size(64 * 1024)
        .signals_based_traps(true);
    let kind = match backend.as_str() {
        "winch" => {
            config.strategy(Strategy::Winch);
            "baseline-jit"
        }
        _ => {
            config
                .strategy(Strategy::Cranelift)
                .wasm_gc(true)
                .wasm_exceptions(true)
                .wasm_threads(true)
                .wasm_wide_arithmetic(true)
                .wasm_custom_page_sizes(true);
            "jit"
        }
    };

    let engine = Engine::new(&config).expect("failed to create wasmtime engine");
    let mut store = Store::new(&engine, ());
    let mut modules: HashMap<String, Module> = HashMap::new();
    let mut instances: HashMap<String, Instance> = HashMap::new();
    let (mut next_mod, mut next_inst) = (1usize, 1usize);

    let stdin = io::stdin();
    for line in stdin.lock().lines() {
        let line = match line {
            Ok(l) => l,
            Err(_) => break,
        };
        let trimmed = line.trim();
        if trimmed.is_empty() {
            continue;
        }
        let req: Request = match serde_json::from_str(trimmed) {
            Ok(r) => r,
            Err(e) => {
                send(json!({"ok": false, "status": "failed", "error": e.to_string()}));
                continue;
            }
        };

        match req.op.as_str() {
            "info" => {
                send(json!({
                    "ok": true,
                    "id": "wasmtime",
                    "version": "52.0.1",
                    "backend": backend,
                    "kind": kind,
                    "rss_bytes": max_rss_bytes(),
                    "capabilities": ["compile", "instantiate", "call", "host_call"]
                }));
            }
            "compile" => {
                let path = match req.path {
                    Some(p) => p,
                    None => {
                        send(json!({"ok": false, "status": "failed", "error": "missing path"}));
                        continue;
                    }
                };
                let bytes = match std::fs::read(&path) {
                    Ok(b) => b,
                    Err(e) => {
                        send(json!({"ok": false, "status": "failed", "error": e.to_string()}));
                        continue;
                    }
                };
                let t0 = Instant::now();
                let res = Module::new(&engine, &bytes);
                let dt = t0.elapsed().as_nanos() as u64;
                match res {
                    Ok(m) => {
                        let id = format!("m{}", next_mod);
                        next_mod += 1;
                        modules.insert(id.clone(), m);
                        send(json!({
                            "ok": true,
                            "module_id": id,
                            "time_ns": dt,
                            "rss_bytes": max_rss_bytes()
                        }));
                    }
                    Err(e) => {
                        send(json!({"ok": false, "status": "failed", "error": e.to_string()}));
                    }
                }
            }
            "instantiate" => {
                let mid = req.module_id.unwrap_or_default();
                let m = match modules.get(&mid) {
                    Some(m) => m,
                    None => {
                        send(json!({"ok": false, "status": "failed", "error": "unknown module"}));
                        continue;
                    }
                };
                let mut linker = Linker::new(&engine);
                if req.imports.as_deref() == Some("host_bench") {
                    let _ = linker.func_wrap("env", "host_id", |x: i32| x);
                    let _ = linker.func_wrap("env", "host_add", |a: i32, b: i32| a.wrapping_add(b));
                }
                let t0 = Instant::now();
                let res = linker.instantiate(&mut store, m);
                let dt = t0.elapsed().as_nanos() as u64;
                match res {
                    Ok(inst) => {
                        let id = format!("i{}", next_inst);
                        next_inst += 1;
                        instances.insert(id.clone(), inst);
                        send(json!({
                            "ok": true,
                            "instance_id": id,
                            "time_ns": dt,
                            "rss_bytes": max_rss_bytes()
                        }));
                    }
                    Err(e) => {
                        send(json!({"ok": false, "status": "failed", "error": e.to_string()}));
                    }
                }
            }
            "call" => {
                let iid = req.instance_id.unwrap_or_default();
                let export = req.export.unwrap_or_default();
                let inst = match instances.get(&iid) {
                    Some(i) => *i,
                    None => {
                        send(json!({"ok": false, "status": "failed", "error": "unknown instance"}));
                        continue;
                    }
                };
                let func = match inst.get_func(&mut store, &export) {
                    Some(f) => f,
                    None => {
                        send(json!({"ok": false, "status": "failed", "error": format!("export not found: {}", export)}));
                        continue;
                    }
                };
                let ty = func.ty(&store);
                let params: Vec<Val> = ty
                    .params()
                    .enumerate()
                    .map(|(i, p)| {
                        let raw = *req.args.get(i).unwrap_or(&0);
                        match p {
                            wasmtime::ValType::I32 => Val::I32(raw as i32),
                            wasmtime::ValType::I64 => Val::I64(raw as i64),
                            wasmtime::ValType::F32 => Val::F32(raw as u32),
                            wasmtime::ValType::F64 => Val::F64(raw),
                            _ => Val::I32(raw as i32),
                        }
                    })
                    .collect();
                let mut results = vec![Val::I32(0); ty.results().len()];
                let samples = req.samples.max(1);
                let repeat = req.repeat.max(1);

                let mut err_msg: Option<String> = None;
                for _ in 0..req.warmup {
                    if let Err(e) = func.call(&mut store, &params, &mut results) {
                        err_msg = Some(e.to_string());
                        break;
                    }
                }
                if let Some(e) = err_msg {
                    send(json!({"ok": false, "status": "failed", "error": e}));
                    continue;
                }

                let mut samples_ns = Vec::with_capacity(samples);
                let mut first_ns = 0u64;
                for s in 0..samples {
                    let t0 = Instant::now();
                    for _ in 0..repeat {
                        if let Err(e) = func.call(&mut store, &params, &mut results) {
                            err_msg = Some(e.to_string());
                            break;
                        }
                    }
                    let dt = t0.elapsed().as_nanos() as u64;
                    if err_msg.is_some() {
                        break;
                    }
                    if s == 0 {
                        first_ns = dt;
                    }
                    samples_ns.push(dt);
                }
                if let Some(e) = err_msg {
                    send(json!({"ok": false, "status": "failed", "error": e}));
                    continue;
                }

                let res_strs: Vec<String> = results
                    .iter()
                    .map(|v| match v {
                        Val::I32(x) => (*x as u32).to_string(),
                        Val::I64(x) => (*x as u64).to_string(),
                        Val::F32(x) => x.to_string(),
                        Val::F64(x) => x.to_string(),
                        _ => "0".to_string(),
                    })
                    .collect();

                send(json!({
                    "ok": true,
                    "first_ns": first_ns,
                    "samples_ns": samples_ns,
                    "rss_bytes": max_rss_bytes(),
                    "results": res_strs
                }));
            }
            "drop" => {
                if let Some(id) = req.instance_id {
                    instances.remove(&id);
                }
                if let Some(id) = req.module_id {
                    modules.remove(&id);
                }
                send(json!({"ok": true}));
            }
            "quit" => {
                send(json!({"ok": true}));
                break;
            }
            other => {
                send(json!({"ok": false, "status": "failed", "error": format!("unknown op: {}", other)}));
            }
        }
    }
}
