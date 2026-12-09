;; wasm-to-host: minimal pure Wasm 1.0 loop calling an imported typed identity host function `env.host_id`.
;; Matches prod wasm.fyi (`mechanisms/wasm-host-wasm-loop`): 1,000,000 typed (i32) -> i32 callbacks per invocation.
(module
  (import "env" "host_id" (func $host_id (param i32) (result i32)))
  (func (export "loop_host") (param $n i32) (result i32)
    (local $i i32)
    (local $acc i32)
    (block $done
      (loop $again
        (br_if $done (i32.ge_u (local.get $i) (local.get $n)))
        (local.set $acc (call $host_id (i32.add (local.get $acc) (i32.const 1))))
        (local.set $i (i32.add (local.get $i) (i32.const 1)))
        (br $again)))
    (local.get $acc)))
