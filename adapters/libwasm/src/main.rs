use libwasm_engine::runtime::{ExternValue, InstanceAddress, Store, Value};
use libwasm_engine::types::{FuncType, ValType};
use libwasm_engine::Module;
use serde::Deserialize;
use serde_json::{json, Value as JsonValue};
use std::collections::HashMap;
use std::io::{self, BufRead, Write};
use std::rc::Rc;
use std::sync::Arc;
use std::time::Instant;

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

fn send(v: JsonValue) {
    let mut out = io::stdout().lock();
    let _ = writeln!(out, "{}", v);
    let _ = out.flush();
}

fn main() {
    let mut backend = "interpreter".to_string();
    let args: Vec<String> = std::env::args().skip(1).collect();
    let mut i = 0;
    while i < args.len() {
        if let Some(val) = args[i].strip_prefix("--backend=") {
            backend = val.to_string();
        } else if args[i] == "--backend" && i + 1 < args.len() {
            backend = args[i + 1].clone();
            i += 1;
        }
        i += 1;
    }

    let is_jit = backend == "jit";
    let kind = if is_jit { "tiered-jit" } else { "interpreter" };
    let version = std::env::var("WASMFYI_LIBWASM_VERSION").unwrap_or_else(|_| "0.0.0".to_string());

    let mut store = Store::new();
    if !is_jit {
        store.disable_jit();
    }

    let mut modules: HashMap<String, Arc<Module>> = HashMap::new();
    let mut instances: HashMap<String, InstanceAddress> = HashMap::new();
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
                    "id": "libwasm",
                    "version": version,
                    "backend": backend,
                    "kind": kind,
                    "rss_bytes": max_rss_bytes(),
                    "capabilities": ["compile", "instantiate", "call", "host_call"]
                }));
            }
            "compile" => {
                let path = req.path.unwrap_or_default();
                let bytes = match std::fs::read(&path) {
                    Ok(b) => b,
                    Err(e) => {
                        send(json!({"ok": false, "status": "failed", "error": e.to_string()}));
                        continue;
                    }
                };
                let t0 = Instant::now();
                let res = libwasm_engine::compile(&bytes);
                let dt = t0.elapsed().as_nanos() as u64;
                match res {
                    Ok(m) => {
                        let id = format!("m{}", next_mod);
                        next_mod += 1;
                        modules.insert(id.clone(), Arc::new(m));
                        send(json!({
                            "ok": true,
                            "module_id": id,
                            "time_ns": dt,
                            "rss_bytes": max_rss_bytes()
                        }));
                    }
                    Err(e) => send(json!({"ok": false, "status": "failed", "error": format!("{:?}", e)})),
                }
            }
            "instantiate" => {
                let mid = req.module_id.unwrap_or_default();
                let m = match modules.get(&mid) {
                    Some(m) => Arc::clone(m),
                    None => {
                        send(json!({"ok": false, "status": "failed", "error": "unknown module"}));
                        continue;
                    }
                };
                let mut import_vals: Vec<ExternValue> = Vec::with_capacity(m.imports.len());
                if req.imports.as_deref() == Some("host_bench") {
                    for imp in &m.imports {
                        if imp.module == "env" && imp.name == "host_id" {
                            let ty = FuncType {
                                params: vec![ValType::I32],
                                results: vec![ValType::I32],
                            };
                            let addr = store.allocate_host_function(
                                ty,
                                Box::new(|_store, args| {
                                    let x = match args.first() { Some(Value::I32(v)) => *v, _ => 0 };
                                    Ok(vec![Value::I32(x)])
                                }),
                            );
                            import_vals.push(ExternValue::Function(addr));
                        } else if imp.module == "env" && imp.name == "host_add" {
                            let ty = FuncType {
                                params: vec![ValType::I32, ValType::I32],
                                results: vec![ValType::I32],
                            };
                            let addr = store.allocate_host_function(
                                ty,
                                Rc::new(|_store: &mut Store, args: &[Value]| {
                                    let a = match args.first() {
                                        Some(Value::I32(x)) => *x,
                                        _ => 0,
                                    };
                                    let b = match args.get(1) {
                                        Some(Value::I32(x)) => *x,
                                        _ => 0,
                                    };
                                    Ok(vec![Value::I32(a.wrapping_add(b))])
                                }),
                            );
                            import_vals.push(ExternValue::Function(addr));
                        }
                    }
                }
                let t0 = Instant::now();
                let res = store.instantiate(m, &import_vals);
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
                    Err(e) => send(json!({"ok": false, "status": "failed", "error": format!("{:?}", e)})),
                }
            }
            "call" => {
                let iid = req.instance_id.unwrap_or_default();
                let export = req.export.unwrap_or_default();
                let inst_addr = match instances.get(&iid) {
                    Some(i) => *i,
                    None => {
                        send(json!({"ok": false, "status": "failed", "error": "unknown instance"}));
                        continue;
                    }
                };
                let func_addr = match store.instance(inst_addr).export(&export) {
                    Some(ExternValue::Function(f)) => f,
                    _ => {
                        send(json!({"ok": false, "status": "failed", "error": format!("export not found: {}", export)}));
                        continue;
                    }
                };
                let param_types: Vec<ValType> = store.function(func_addr).ty.params.to_vec();
                let params: Vec<Value> = param_types
                    .iter()
                    .enumerate()
                    .map(|(i, p)| {
                        let raw = *req.args.get(i).unwrap_or(&0);
                        match p {
                            ValType::I32 => Value::I32(raw as i32),
                            ValType::I64 => Value::I64(raw as i64),
                            ValType::F32 => Value::F32(raw as u32),
                            ValType::F64 => Value::F64(raw),
                            _ => Value::I32(raw as i32),
                        }
                    })
                    .collect();

                let samples = req.samples.max(1);
                let repeat = req.repeat.max(1);

                let mut err_msg: Option<String> = None;
                for _ in 0..req.warmup {
                    if let Err(e) = store.invoke(func_addr, &params) {
                        err_msg = Some(format!("{:?}", e));
                        break;
                    }
                }
                if let Some(e) = err_msg {
                    send(json!({"ok": false, "status": "failed", "error": e}));
                    continue;
                }

                let mut samples_ns = Vec::with_capacity(samples);
                let mut first_ns = 0u64;
                let mut last_results: Vec<Value> = Vec::new();
                for s in 0..samples {
                    let t0 = Instant::now();
                    for _ in 0..repeat {
                        match store.invoke(func_addr, &params) {
                            Ok(vals) => {
                                last_results.clear();
                                last_results.extend_from_slice(&vals);
                            }
                            Err(e) => {
                                err_msg = Some(format!("{:?}", e));
                                break;
                            }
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

                let res_strs: Vec<String> = last_results
                    .iter()
                    .map(|v| match v {
                        Value::I32(x) => (*x as u32).to_string(),
                        Value::I64(x) => (*x as u64).to_string(),
                        Value::F32(x) => x.to_string(),
                        Value::F64(x) => x.to_string(),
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
            other => send(json!({"ok": false, "status": "failed", "error": format!("unknown op: {}", other)})),
        }
    }
}
