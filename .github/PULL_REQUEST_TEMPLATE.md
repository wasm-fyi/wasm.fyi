## Summary
<!-- Describe the adapter addition, runtime version upgrade, or change. -->

## Adapter Track & Policy Checklist
Please verify all applicable items against [GOVERNANCE.md](GOVERNANCE.md):

- [ ] **Track:** `default` (Production-Safe) or `tuned` (Opt-In — explicitly labeled)
- [ ] **Safety:** Memory bounds checks, stack guards, and Wasm trap semantics remain fully enabled (guard pages / signal-based bounds checks are allowed; unsafe memory modes are disallowed).
- [ ] **Serial function codegen:** Parallel/background/async compilation threads are disabled (`1` compiler thread) for single-core compile-time fairness.
- [ ] **No persistent code cache:** Each launch compiles from raw `.wasm` bytes without reusing cached machine code across launches.
- [ ] **Version pinned & reported:** Adapter `info` response reports the exact upstream runtime version (not `0.1.0` or `"latest"`).
- [ ] **Protocol & oracle test passed:** `./bin/wasmfyi adapters test <id>` passes locally.
- [ ] **No native code size (`code_bytes`) emitted.**
