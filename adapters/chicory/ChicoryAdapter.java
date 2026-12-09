import com.dylibso.chicory.compiler.MachineFactoryCompiler;
import com.dylibso.chicory.runtime.*;
import com.dylibso.chicory.wasm.Parser;
import com.dylibso.chicory.wasm.WasmModule;
import com.dylibso.chicory.wasm.types.ValueType;
import java.io.*;
import java.nio.file.Path;
import java.util.*;
import java.util.function.Function;

public class ChicoryAdapter {
    static String jsonStr(String line, String key) {
        String pat = "\"" + key + "\":\"";
        int i = line.indexOf(pat);
        if (i < 0) return "";
        i += pat.length();
        int j = line.indexOf('"', i);
        return j < 0 ? "" : line.substring(i, j);
    }
    static int jsonInt(String line, String key, int def) {
        String pat = "\"" + key + "\":";
        int i = line.indexOf(pat);
        if (i < 0) return def;
        i += pat.length();
        int j = i;
        while (j < line.length() && (Character.isDigit(line.charAt(j)) || line.charAt(j) == '-')) j++;
        return j == i ? def : Integer.parseInt(line.substring(i, j));
    }
    static long[] jsonArgs(String line) {
        int i = line.indexOf("\"args\":");
        if (i < 0) return new long[0];
        int s = line.indexOf('[', i), e = line.indexOf(']', s);
        if (s < 0 || e < 0) return new long[0];
        String body = line.substring(s + 1, e).trim();
        if (body.isEmpty()) return new long[0];
        String[] parts = body.split(",");
        long[] out = new long[parts.length];
        for (int k = 0; k < parts.length; k++) out[k] = Long.parseUnsignedLong(parts[k].trim().replace("\"", ""));
        return out;
    }
    public static void main(String[] args) throws Exception {
        String backend = "interpreter";
        for (String a : args) if (a.startsWith("--backend=")) backend = a.substring(10);
        Map<String, WasmModule> mods = new HashMap<>();
        Map<String, Function<Instance, Machine>> factories = new HashMap<>();
        Map<String, Instance> insts = new HashMap<>();
        Map<String, WasmModule> instMods = new HashMap<>();
        int nextM = 1, nextI = 1;
        BufferedReader br = new BufferedReader(new InputStreamReader(System.in));
        String line;
        while ((line = br.readLine()) != null) {
            String op = jsonStr(line, "op");
            try {
                if ("info".equals(op)) {
                    System.out.println("{\"ok\":true,\"id\":\"chicory\",\"version\":\"1.7.5\",\"backend\":\"" + backend + "\",\"kind\":\"" + ("compiler".equals(backend) ? "jit" : "interpreter") + "\",\"capabilities\":[\"compile\",\"instantiate\",\"call\",\"host_call\"]}");
                } else if ("compile".equals(op)) {
                    Path p = Path.of(jsonStr(line, "path"));
                    byte[] bytes = java.nio.file.Files.readAllBytes(p);
                    long t0 = System.nanoTime();
                    WasmModule m = Parser.parse(bytes);
                    Function<Instance, Machine> mf = "compiler".equals(backend) ? MachineFactoryCompiler.compile(m) : null;
                    long dt = System.nanoTime() - t0;
                    String id = "m" + (nextM++);
                    mods.put(id, m);
                    if (mf != null) factories.put(id, mf);
                    System.out.println("{\"ok\":true,\"module_id\":\"" + id + "\",\"time_ns\":" + dt + "}");
                } else if ("instantiate".equals(op)) {
                    String mid = jsonStr(line, "module_id");
                    WasmModule m = mods.get(mid);
                    String imp = jsonStr(line, "imports");
                    Instance.Builder b = Instance.builder(m);
                    if ("compiler".equals(backend)) {
                        Function<Instance, Machine> mf = factories.get(mid);
                        if (mf != null) b.withMachineFactory(mf);
                    }
                    if ("host_bench".equals(imp)) {
                        HostFunction hfId = new HostFunction("env", "host_id", List.of(ValueType.I32), List.of(ValueType.I32),
                            (Instance inst, long... a) -> new long[] { a[0] & 0xffffffffL });
                        HostFunction hf = new HostFunction("env", "host_add", List.of(ValueType.I32, ValueType.I32), List.of(ValueType.I32),
                            (Instance inst, long... a) -> new long[] { (a[0] + a[1]) & 0xffffffffL });
                        b.withImportValues(ImportValues.builder().addFunction(hfId, hf).build());
                    }
                    long t0 = System.nanoTime();
                    Instance inst = b.build();
                    long dt = System.nanoTime() - t0;
                    String id = "i" + (nextI++);
                    insts.put(id, inst);
                    instMods.put(id, m);
                    System.out.println("{\"ok\":true,\"instance_id\":\"" + id + "\",\"time_ns\":" + dt + "}");
                } else if ("call".equals(op)) {
                    String iid = jsonStr(line, "instance_id");
                    String expName = jsonStr(line, "export");
                    Instance inst = insts.get(iid);
                    WasmModule wm = instMods.get(iid);
                    ExportFunction fn = inst.export(expName);
                    long[] callArgs = jsonArgs(line);
                    int samples = Math.max(1, jsonInt(line, "samples", 1));
                    int warmup = Math.max(0, jsonInt(line, "warmup", 0));
                    int repeat = Math.max(1, jsonInt(line, "repeat", 1));
                    long[] last = new long[0];
                    for (int w = 0; w < warmup; w++) last = fn.apply(callArgs);
                    long[] times = new long[samples];
                    for (int s = 0; s < samples; s++) {
                        long t0 = System.nanoTime();
                        for (int r = 0; r < repeat; r++) last = fn.apply(callArgs);
                        times[s] = System.nanoTime() - t0;
                    }
                    List<com.dylibso.chicory.wasm.types.ValType> retTypes = null;
                    if (wm != null) {
                        int expCount = wm.exportSection().exportCount();
                        int impFuncs = wm.importSection().count(com.dylibso.chicory.wasm.types.ExternalType.FUNCTION);
                        for (int ei = 0; ei < expCount; ei++) {
                            var ex = wm.exportSection().getExport(ei);
                            if (expName.equals(ex.name())) {
                                int fIdx = ex.index();
                                if (fIdx >= impFuncs) {
                                    int tIdx = wm.functionSection().getFunctionType(fIdx - impFuncs);
                                    retTypes = wm.typeSection().getType(tIdx).returns();
                                }
                                break;
                            }
                        }
                    }
                    StringBuilder sb = new StringBuilder();
                    sb.append("{\"ok\":true,\"first_ns\":").append(times[0]).append(",\"samples_ns\":[");
                    for (int s = 0; s < samples; s++) { if (s > 0) sb.append(','); sb.append(times[s]); }
                    sb.append("],\"results\":[");
                    for (int r = 0; r < last.length; r++) {
                        if (r > 0) sb.append(',');
                        long v = last[r];
                        if (retTypes != null && r < retTypes.size() && (retTypes.get(r).equals(com.dylibso.chicory.wasm.types.ValType.I32) || retTypes.get(r).equals(com.dylibso.chicory.wasm.types.ValType.F32))) {
                            v = v & 0xffffffffL;
                        }
                        sb.append('"').append(Long.toUnsignedString(v)).append('"');
                    }
                    sb.append("]}");
                    System.out.println(sb);
                } else if ("drop".equals(op)) {
                    System.out.println("{\"ok\":true}");
                } else if ("quit".equals(op)) {
                    System.out.println("{\"ok\":true}");
                    break;
                }
            } catch (Throwable t) {
                System.out.println("{\"ok\":false,\"status\":\"failed\",\"error\":\"" + String.valueOf(t.getMessage()).replace("\"", "'") + "\"}");
            }
            System.out.flush();
        }
    }
}
