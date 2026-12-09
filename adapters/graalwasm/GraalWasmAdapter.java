import java.io.*;
import java.nio.file.*;
import java.util.*;
import org.graalvm.polyglot.*;
import org.graalvm.polyglot.io.ByteSequence;
import org.graalvm.polyglot.proxy.*;

public class GraalWasmAdapter {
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
    static Object[] jsonArgs(String line) {
        int i = line.indexOf("\"args\":");
        if (i < 0) return new Object[0];
        int s = line.indexOf('[', i), e = line.indexOf(']', s);
        if (s < 0 || e < 0) return new Object[0];
        String body = line.substring(s + 1, e).trim();
        if (body.isEmpty()) return new Object[0];
        String[] parts = body.split(",");
        Object[] out = new Object[parts.length];
        for (int k = 0; k < parts.length; k++) out[k] = (int) Long.parseUnsignedLong(parts[k].trim().replace("\"", ""));
        return out;
    }
    public static void main(String[] args) throws Exception {
        Context ctx = Context.newBuilder("wasm").build();
        Map<String, Source> mods = new HashMap<>();
        Map<String, Value> insts = new HashMap<>();
        int nextM = 1, nextI = 1;
        BufferedReader br = new BufferedReader(new InputStreamReader(System.in));
        String line;
        while ((line = br.readLine()) != null) {
            String op = jsonStr(line, "op");
            try {
                if ("info".equals(op)) {
                    System.out.println("{\"ok\":true,\"id\":\"graalwasm\",\"version\":\"25.6.5.1\",\"backend\":\"truffle-jit\",\"kind\":\"tiered-jit\",\"capabilities\":[\"compile\",\"instantiate\",\"call\"]}");
                } else if ("compile".equals(op)) {
                    byte[] bytes = Files.readAllBytes(Path.of(jsonStr(line, "path")));
                    long t0 = System.nanoTime();
                    Source src = Source.newBuilder("wasm", ByteSequence.create(bytes), "m" + nextM).build();
                    long dt = System.nanoTime() - t0;
                    String id = "m" + (nextM++);
                    mods.put(id, src);
                    System.out.println("{\"ok\":true,\"module_id\":\"" + id + "\",\"time_ns\":" + dt + "}");
                } else if ("instantiate".equals(op)) {
                    Source src = mods.get(jsonStr(line, "module_id"));
                    String imp = jsonStr(line, "imports");
                    long t0 = System.nanoTime();
                    Value mod = ctx.eval(src);
                    Value inst;
                    if ("host_bench".equals(imp)) {
                        ProxyExecutable hostId = (Value... a) -> a[0].asInt();
                        ProxyExecutable hostAdd = (Value... a) -> a[0].asInt() + a[1].asInt();
                        ProxyObject envMod = ProxyObject.fromMap(Map.of("host_id", hostId, "host_add", hostAdd));
                        ProxyObject importObj = ProxyObject.fromMap(Map.of("env", envMod));
                        inst = mod.newInstance(importObj);
                    } else {
                        inst = mod.newInstance();
                    }
                    long dt = System.nanoTime() - t0;
                    String id = "i" + (nextI++);
                    insts.put(id, inst);
                    System.out.println("{\"ok\":true,\"instance_id\":\"" + id + "\",\"time_ns\":" + dt + "}");
                } else if ("call".equals(op)) {
                    Value inst = insts.get(jsonStr(line, "instance_id"));
                    Value fn = inst.getMember("exports").getMember(jsonStr(line, "export"));
                    Object[] callArgs = jsonArgs(line);
                    int samples = Math.max(1, jsonInt(line, "samples", 1));
                    int warmup = Math.max(0, jsonInt(line, "warmup", 0));
                    int repeat = Math.max(1, jsonInt(line, "repeat", 1));
                    Value last = null;
                    for (int w = 0; w < warmup; w++) last = fn.execute(callArgs);
                    long[] times = new long[samples];
                    for (int s = 0; s < samples; s++) {
                        long t0 = System.nanoTime();
                        for (int r = 0; r < repeat; r++) last = fn.execute(callArgs);
                        times[s] = System.nanoTime() - t0;
                    }
                    String resStr = last == null ? "0" : Long.toUnsignedString(last.fitsInInt() ? Integer.toUnsignedLong(last.asInt()) : last.asLong());
                    StringBuilder sb = new StringBuilder();
                    sb.append("{\"ok\":true,\"first_ns\":").append(times[0]).append(",\"samples_ns\":[");
                    for (int s = 0; s < samples; s++) { if (s > 0) sb.append(','); sb.append(times[s]); }
                    sb.append("],\"results\":[\"").append(resStr).append("\"]}");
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
        ctx.close();
    }
}
