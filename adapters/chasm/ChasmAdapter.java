import io.github.charlietap.chasm.config.ModuleConfig;
import io.github.charlietap.chasm.config.RuntimeConfig;
import io.github.charlietap.chasm.embedding.FunctionKt;
import io.github.charlietap.chasm.embedding.InstanceKt;
import io.github.charlietap.chasm.embedding.InvokeKt;
import io.github.charlietap.chasm.embedding.ModuleKt;
import io.github.charlietap.chasm.embedding.StoreKt;
import io.github.charlietap.chasm.embedding.shapes.ChasmResult;
import io.github.charlietap.chasm.embedding.shapes.Import;
import io.github.charlietap.chasm.embedding.shapes.Instance;
import io.github.charlietap.chasm.embedding.shapes.Store;
import io.github.charlietap.chasm.host.HostFunction;
import io.github.charlietap.chasm.host.HostModuleInstance;
import io.github.charlietap.chasm.host.HostResources;
import io.github.charlietap.chasm.runtime.value.ExecutionValue;
import io.github.charlietap.chasm.runtime.value.NumberValue;
import io.github.charlietap.chasm.type.FunctionType;
import io.github.charlietap.chasm.type.NumberType;
import io.github.charlietap.chasm.type.ValueType;
import java.io.*;
import java.lang.invoke.MethodHandle;
import java.lang.invoke.MethodHandles;
import java.lang.invoke.MethodType;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.*;

public class ChasmAdapter {
    static final MethodHandle BOX_I32;
    static final MethodHandle BOX_VALTYPE_NUM;
    static {
        try {
            var lk = MethodHandles.lookup();
            BOX_I32 = lk.findStatic(NumberValue.I32.class, "box-impl", MethodType.methodType(NumberValue.I32.class, int.class));
            BOX_VALTYPE_NUM = lk.findStatic(ValueType.Number.class, "box-impl", MethodType.methodType(ValueType.Number.class, NumberType.class));
        } catch (Throwable t) {
            throw new RuntimeException(t);
        }
    }

    static ExecutionValue boxI32(int v) {
        try { return (NumberValue.I32) BOX_I32.invokeExact(v); }
        catch (Throwable t) { throw new RuntimeException(t); }
    }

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
    static List<ExecutionValue> jsonArgs(String line) {
        int i = line.indexOf("\"args\":");
        if (i < 0) return Collections.emptyList();
        int s = line.indexOf('[', i), e = line.indexOf(']', s);
        if (s < 0 || e < 0) return Collections.emptyList();
        String body = line.substring(s + 1, e).trim();
        if (body.isEmpty()) return Collections.emptyList();
        String[] parts = body.split(",");
        List<ExecutionValue> out = new ArrayList<>(parts.length);
        for (String p : parts) {
            long v = Long.parseUnsignedLong(p.trim().replace("\"", ""));
            out.add(boxI32((int) v));
        }
        return out;
    }

    static String formatVal(ExecutionValue ev) {
        if (ev instanceof NumberValue.I32 x) return Long.toUnsignedString(x.getValue() & 0xffffffffL);
        if (ev instanceof NumberValue.I64 x) return Long.toUnsignedString(x.getValue());
        if (ev instanceof NumberValue.F32 x) return Long.toUnsignedString(Float.floatToRawIntBits(x.getValue()) & 0xffffffffL);
        if (ev instanceof NumberValue.F64 x) return Long.toUnsignedString(Double.doubleToRawLongBits(x.getValue()));
        return "0";
    }

    @SuppressWarnings("unchecked")
    public static void main(String[] args) throws Exception {
        Map<String, io.github.charlietap.chasm.embedding.shapes.Module> mods = new HashMap<>();
        Map<String, Store> stores = new HashMap<>();
        Map<String, Instance> insts = new HashMap<>();
        int nextM = 1, nextI = 1;
        BufferedReader br = new BufferedReader(new InputStreamReader(System.in));
        String line;
        while ((line = br.readLine()) != null) {
            String op = jsonStr(line, "op");
            try {
                if ("info".equals(op)) {
                    System.out.println("{\"ok\":true,\"id\":\"chasm\",\"version\":\"2.5.0\",\"backend\":\"interpreter\",\"kind\":\"interpreter\",\"capabilities\":[\"compile\",\"instantiate\",\"call\",\"host_call\"]}");
                } else if ("compile".equals(op)) {
                    byte[] bytes = Files.readAllBytes(Path.of(jsonStr(line, "path")));
                    long t0 = System.nanoTime();
                    ChasmResult<?, ?> res = ModuleKt.module(bytes, new ModuleConfig());
                    long dt = System.nanoTime() - t0;
                    if (!(res instanceof ChasmResult.Success<?> ok)) {
                        System.out.println("{\"ok\":false,\"status\":\"failed\",\"error\":\"" + String.valueOf(res).replace("\"", "'") + "\"}");
                        continue;
                    }
                    String id = "m" + (nextM++);
                    mods.put(id, (io.github.charlietap.chasm.embedding.shapes.Module) ok.getResult());
                    System.out.println("{\"ok\":true,\"module_id\":\"" + id + "\",\"time_ns\":" + dt + "}");
                } else if ("instantiate".equals(op)) {
                    io.github.charlietap.chasm.embedding.shapes.Module m = mods.get(jsonStr(line, "module_id"));
                    String imp = jsonStr(line, "imports");
                    Store store = StoreKt.store();
                    List<Import> imports = new ArrayList<>();
                    if ("host_bench".equals(imp)) {
                        ValueType i32Type = (ValueType.Number) BOX_VALTYPE_NUM.invokeExact(NumberType.I32);
                        FunctionType fnIdType = (FunctionType) FunctionType.class.getConstructor(List.class, List.class, kotlin.jvm.internal.DefaultConstructorMarker.class).newInstance(List.of(i32Type), List.of(i32Type), null);
                        HostFunction hfId = (long[] stack, HostModuleInstance mi, HostResources hr, int params, int results) -> {
                            stack[results] = stack[params] & 0xffffffffL;
                        };
                        imports.add(new Import("env", "host_id", FunctionKt.function(store, fnIdType, hfId)));
                        FunctionType fnType = (FunctionType) FunctionType.class.getConstructor(List.class, List.class, kotlin.jvm.internal.DefaultConstructorMarker.class).newInstance(List.of(i32Type, i32Type), List.of(i32Type), null);
                        HostFunction hf = (long[] stack, HostModuleInstance mi, HostResources hr, int params, int results) -> {
                            int a = (int) stack[params];
                            int b = (int) stack[params + 1];
                            stack[results] = (a + b) & 0xffffffffL;
                        };
                        imports.add(new Import("env", "host_add", FunctionKt.function(store, fnType, hf)));
                    }
                    long t0 = System.nanoTime();
                    ChasmResult<?, ?> res = InstanceKt.instance(store, m, imports, new RuntimeConfig());
                    long dt = System.nanoTime() - t0;
                    if (!(res instanceof ChasmResult.Success<?> ok)) {
                        System.out.println("{\"ok\":false,\"status\":\"failed\",\"error\":\"" + String.valueOf(res).replace("\"", "'") + "\"}");
                        continue;
                    }
                    String id = "i" + (nextI++);
                    stores.put(id, store);
                    insts.put(id, (Instance) ok.getResult());
                    System.out.println("{\"ok\":true,\"instance_id\":\"" + id + "\",\"time_ns\":" + dt + "}");
                } else if ("call".equals(op)) {
                    String iid = jsonStr(line, "instance_id");
                    String expName = jsonStr(line, "export");
                    Store store = stores.get(iid);
                    Instance inst = insts.get(iid);
                    List<ExecutionValue> callArgs = jsonArgs(line);
                    int samples = Math.max(1, jsonInt(line, "samples", 1));
                    int warmup = Math.max(0, jsonInt(line, "warmup", 0));
                    int repeat = Math.max(1, jsonInt(line, "repeat", 1));
                    List<ExecutionValue> last = Collections.emptyList();
                    for (int w = 0; w < warmup; w++) {
                        ChasmResult<?, ?> r = InvokeKt.invoke(store, inst, expName, callArgs);
                        if (!(r instanceof ChasmResult.Success<?> ok)) throw new RuntimeException(String.valueOf(r));
                        last = (List<ExecutionValue>) ok.getResult();
                    }
                    long[] times = new long[samples];
                    for (int s = 0; s < samples; s++) {
                        long t0 = System.nanoTime();
                        for (int r = 0; r < repeat; r++) {
                            ChasmResult<?, ?> res = InvokeKt.invoke(store, inst, expName, callArgs);
                            if (!(res instanceof ChasmResult.Success<?> ok)) throw new RuntimeException(String.valueOf(res));
                            last = (List<ExecutionValue>) ok.getResult();
                        }
                        times[s] = System.nanoTime() - t0;
                    }
                    StringBuilder sb = new StringBuilder();
                    sb.append("{\"ok\":true,\"first_ns\":").append(times[0]).append(",\"samples_ns\":[");
                    for (int s = 0; s < samples; s++) { if (s > 0) sb.append(','); sb.append(times[s]); }
                    sb.append("],\"results\":[");
                    for (int r = 0; r < last.size(); r++) {
                        if (r > 0) sb.append(',');
                        sb.append('"').append(formatVal(last.get(r))).append('"');
                    }
                    sb.append("]}");
                    System.out.println(sb.toString());
                } else if ("quit".equals(op)) {
                    System.out.println("{\"ok\":true}");
                    break;
                } else {
                    System.out.println("{\"ok\":false,\"status\":\"unsupported\",\"error\":\"unknown op\"}");
                }
            } catch (Throwable t) {
                System.out.println("{\"ok\":false,\"status\":\"failed\",\"error\":\"" + String.valueOf(t).replace("\"", "'").replace("\n", " ") + "\"}");
            }
        }
    }
}
