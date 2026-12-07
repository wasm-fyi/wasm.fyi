;; wasm-to-host: minimal pure Wasm 1.0 loop calling an imported host function `env.host_add`.
;; Measures Wasm -> Host -> Wasm callback latency amortized over `n` iterations.
(module
  (import "env" "host_add" (func $host_add (param i32 i32) (result i32)))
  (func (export "loop_host") (param $n i32) (result i32)
    (local $i i32)
    (local $acc i32)
    (block $done
      (loop $again
        (br_if $done (i32.ge_u (local.get $i) (local.get $n)))
        (local.set $acc (call $host_add (local.get $acc) (i32.const 1)))
        (local.set $i (i32.add (local.get $i) (i32.const 1)))
        (br $again)))
    (local.get $acc)))
