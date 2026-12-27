// Shared by the UI and the build-time machine-readable exports.
import type { MetricKey } from './types';

export const MET: Record<MetricKey, { l: string; short: string; g: "lat" | "mem"; c: number; u: string }> = {
  compile: { l: 'Compilation', short: 'Compile', g: 'lat', c: 0, u: 'ms' },
  rssCompile: { l: 'Compilation peak RSS', short: 'Compile RSS', g: 'mem', c: 0, u: 'MiB' },
  inst: { l: 'Instantiation', short: 'Instantiate', g: 'lat', c: 1, u: 'ms' },
  rssInst: { l: 'Instantiate run peak RSS', short: 'Instantiate RSS', g: 'mem', c: 1, u: 'MiB' },
  first: { l: 'First call', short: 'First call', g: 'lat', c: 2, u: 'ms' },
  steady: { l: 'Steady execution (per iteration)', short: 'Steady exec', g: 'lat', c: 3, u: 'ms' },
  rss: { l: 'Steady run peak RSS', short: 'Steady RSS', g: 'mem', c: 2, u: 'MiB' }
};
export const PHASE_NOTE: Record<MetricKey, string> = {
  compile: 'Compilation: validation + upfront compilation until the module object is ready. Eager compilers compile all functions here; lazy and tiered backends (badged lazy) defer codegen to first call; C/LLVM AOT includes full ahead-of-time compilation. Use Cold start (compilation + instantiate + first call) for an apples-to-apples startup comparison.',
  rssCompile: 'Process-lifetime peak RSS for compilation, from its recorded timing or memory source pass. C AOT uses the larger of the transpiler and native compiler/linker process peaks. Each trial supplies one RSS observation; inner timing samples do not add independent RSS observations.',
  inst: 'Instantiation (spec-shared): imports resolved, memories/tables allocated, data/elem segments applied, and the module start function invoked if one is declared. An exported _start is not part of instantiation.',
  rssInst: 'Process-lifetime peak RSS for instantiation, retaining its recorded source pass and collector. No phase subtraction or heap substitution.',
  first: 'First call: the first invocation of the entry export (e.g. _start), measured separately. Includes any lazy compilation and tier-up deferred from compilation.',
  steady: 'Steady execution (spec-shared): warm execution after warmup/tier-up; each plotted sample is normalized per iteration.',
  rss: 'Process-lifetime peak RSS from its recorded source pass. Includes adapter and runtime; timing-pass RSS stays tied to its trial. No phase subtraction or heap substitution.',
};
