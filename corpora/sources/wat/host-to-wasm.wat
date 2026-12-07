;; host-to-wasm: minimal pure Wasm 1.0 export for measuring Host -> Wasm -> Host call latency.
;; The host calls `call_id(x)` in a calibrated tight loop and divides elapsed time by iterations.
(module
  (func (export "call_id") (param i32) (result i32)
    local.get 0
    i32.const 1
    i32.add))
