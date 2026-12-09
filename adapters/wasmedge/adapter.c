/* Minimal C NDJSON-over-stdio adapter for WasmEdge C API. */
#include <stdio.h>
#include <stdlib.h>
#include <stdint.h>
#include <string.h>
#include <time.h>
#include <sys/resource.h>
#include <wasmedge/wasmedge.h>

static uint64_t now_ns(void) {
  struct timespec ts;
#ifdef __APPLE__
  clock_gettime(CLOCK_UPTIME_RAW, &ts);
#else
  clock_gettime(CLOCK_MONOTONIC, &ts);
#endif
  return (uint64_t)ts.tv_sec * 1000000000ULL + (uint64_t)ts.tv_nsec;
}

static uint64_t max_rss_bytes(void) {
  struct rusage ru;
  if (getrusage(RUSAGE_SELF, &ru) != 0) return 0;
#ifdef __APPLE__
  return (uint64_t)ru.ru_maxrss;
#else
  return (uint64_t)ru.ru_maxrss * 1024ULL;
#endif
}

static WasmEdge_Result host_id_cb(void *Data, const WasmEdge_CallingFrameContext *Frame,
                                  const WasmEdge_Value *In, WasmEdge_Value *Out) {
  (void)Data; (void)Frame;
  Out[0] = WasmEdge_ValueGenI32(WasmEdge_ValueGetI32(In[0]));
  return WasmEdge_Result_Success;
}

static WasmEdge_Result host_add_cb(void *Data, const WasmEdge_CallingFrameContext *Frame,
                                   const WasmEdge_Value *In, WasmEdge_Value *Out) {
  (void)Data; (void)Frame;
  int32_t a = WasmEdge_ValueGetI32(In[0]);
  int32_t b = WasmEdge_ValueGetI32(In[1]);
  Out[0] = WasmEdge_ValueGenI32(a + b);
  return WasmEdge_Result_Success;
}

static int json_str(const char *line, const char *key, char *out, size_t out_sz) {
  char pat[64];
  snprintf(pat, sizeof(pat), "\"%s\":\"", key);
  const char *p = strstr(line, pat);
  if (!p) { snprintf(pat, sizeof(pat), "\"%s\": \"", key); p = strstr(line, pat); }
  if (!p) return 0;
  p += strlen(pat);
  size_t i = 0;
  while (*p && *p != '"' && i + 1 < out_sz) { if (*p == '\\' && p[1]) p++; out[i++] = *p++; }
  out[i] = '\0';
  return 1;
}

static long long json_int(const char *line, const char *key, long long def) {
  char pat[64];
  snprintf(pat, sizeof(pat), "\"%s\":", key);
  const char *p = strstr(line, pat);
  if (!p) return def;
  p += strlen(pat);
  while (*p == ' ') p++;
  return strtoll(p, NULL, 10);
}

static int json_args(const char *line, uint64_t *args, int max_args) {
  const char *p = strstr(line, "\"args\":");
  if (!p) return 0;
  p = strchr(p, '[');
  if (!p) return 0;
  p++;
  int n = 0;
  while (*p && *p != ']' && n < max_args) {
    while (*p == ' ' || *p == ',' || *p == '"') p++;
    if (*p == ']' || !*p) break;
    char *end = NULL;
    args[n++] = strtoull(p, &end, 10);
    if (!end || end == p) break;
    p = end;
    while (*p == '"') p++;
  }
  return n;
}

int main(int argc, char **argv) {
  const char *backend = "interpreter";
  for (int i = 1; i < argc; i++) {
    if (strncmp(argv[i], "--backend=", 10) == 0) backend = argv[i] + 10;
  }

  WasmEdge_ConfigureContext *conf = WasmEdge_ConfigureCreate();
  WasmEdge_VMContext *vm = WasmEdge_VMCreate(conf, NULL);

  char line[65536];
  while (fgets(line, sizeof(line), stdin)) {
    char op[32] = {0};
    if (!json_str(line, "op", op, sizeof(op))) continue;

    if (strcmp(op, "info") == 0) {
      printf("{\"ok\":true,\"id\":\"wasmedge\",\"version\":\"%s\",\"backend\":\"%s\",\"kind\":\"%s\",\"rss_bytes\":%llu,\"capabilities\":[\"compile\",\"instantiate\",\"call\",\"host_call\"]}\n",
             WasmEdge_VersionGet(), backend, strcmp(backend, "aot") == 0 ? "aot" : "interpreter",
             (unsigned long long)max_rss_bytes());
    } else if (strcmp(op, "compile") == 0) {
      char path[4096] = {0};
      json_str(line, "path", path, sizeof(path));
      FILE *f = fopen(path, "rb");
      if (!f) { printf("{\"ok\":false,\"status\":\"failed\",\"error\":\"cannot open wasm\"}\n"); fflush(stdout); continue; }
      fseek(f, 0, SEEK_END); long sz = ftell(f); fseek(f, 0, SEEK_SET);
      uint8_t *buf = (uint8_t *)malloc((size_t)sz);
      size_t nread = fread(buf, 1, (size_t)sz, f); fclose(f);
      uint64_t t0 = now_ns();
      WasmEdge_Result r = WasmEdge_VMLoadWasmFromBuffer(vm, buf, (uint32_t)nread);
      if (WasmEdge_ResultOK(r)) r = WasmEdge_VMValidate(vm);
      uint64_t dt = now_ns() - t0;
      free(buf);
      if (!WasmEdge_ResultOK(r)) printf("{\"ok\":false,\"status\":\"failed\",\"error\":\"%s\"}\n", WasmEdge_ResultGetMessage(r));
      else printf("{\"ok\":true,\"module_id\":\"m1\",\"time_ns\":%llu,\"rss_bytes\":%llu}\n",
                  (unsigned long long)dt, (unsigned long long)max_rss_bytes());
    } else if (strcmp(op, "instantiate") == 0) {
      char imports[64] = {0};
      json_str(line, "imports", imports, sizeof(imports));
      if (strcmp(imports, "host_bench") == 0) {
        WasmEdge_String mod_name = WasmEdge_StringCreateByCString("env");
        WasmEdge_ModuleInstanceContext *host = WasmEdge_ModuleInstanceCreate(mod_name);
        WasmEdge_ValType params1[1] = { WasmEdge_ValTypeGenI32() };
        WasmEdge_ValType returns[1] = { WasmEdge_ValTypeGenI32() };
        WasmEdge_FunctionTypeContext *fty1 = WasmEdge_FunctionTypeCreate(params1, 1, returns, 1);
        WasmEdge_FunctionInstanceContext *finst1 = WasmEdge_FunctionInstanceCreate(fty1, host_id_cb, NULL, 0);
        WasmEdge_String fn_id = WasmEdge_StringCreateByCString("host_id");
        WasmEdge_ModuleInstanceAddFunction(host, fn_id, finst1);
        WasmEdge_StringDelete(fn_id);
        WasmEdge_FunctionTypeDelete(fty1);
        WasmEdge_ValType params[2] = { WasmEdge_ValTypeGenI32(), WasmEdge_ValTypeGenI32() };
        WasmEdge_FunctionTypeContext *fty = WasmEdge_FunctionTypeCreate(params, 2, returns, 1);
        WasmEdge_FunctionInstanceContext *finst = WasmEdge_FunctionInstanceCreate(fty, host_add_cb, NULL, 0);
        WasmEdge_String fn_name = WasmEdge_StringCreateByCString("host_add");
        WasmEdge_ModuleInstanceAddFunction(host, fn_name, finst);
        WasmEdge_VMRegisterModuleFromImport(vm, host);
        WasmEdge_StringDelete(fn_name);
        WasmEdge_StringDelete(mod_name);
        WasmEdge_FunctionTypeDelete(fty);
      }
      uint64_t t0 = now_ns();
      WasmEdge_Result r = WasmEdge_VMInstantiate(vm);
      uint64_t dt = now_ns() - t0;
      if (!WasmEdge_ResultOK(r)) printf("{\"ok\":false,\"status\":\"failed\",\"error\":\"%s\"}\n", WasmEdge_ResultGetMessage(r));
      else printf("{\"ok\":true,\"instance_id\":\"i1\",\"time_ns\":%llu,\"rss_bytes\":%llu}\n",
                  (unsigned long long)dt, (unsigned long long)max_rss_bytes());
    } else if (strcmp(op, "call") == 0) {
      char exp[256] = {0};
      json_str(line, "export", exp, sizeof(exp));
      int samples = (int)json_int(line, "samples", 1); if (samples < 1) samples = 1;
      int warmup = (int)json_int(line, "warmup", 0);
      int repeat = (int)json_int(line, "repeat", 1); if (repeat < 1) repeat = 1;
      uint64_t raw_args[8] = {0};
      int argc_n = json_args(line, raw_args, 8);
      WasmEdge_Value params[8];
      for (int i = 0; i < argc_n; i++) params[i] = WasmEdge_ValueGenI32((int32_t)raw_args[i]);
      WasmEdge_Value returns[1];
      WasmEdge_String fn_name = WasmEdge_StringCreateByCString(exp);
      WasmEdge_Result r = WasmEdge_Result_Success;
      for (int w = 0; w < warmup && WasmEdge_ResultOK(r); w++) {
        r = WasmEdge_VMExecute(vm, fn_name, params, (uint32_t)argc_n, returns, 1);
      }
      uint64_t *s_ns = (uint64_t *)malloc(sizeof(uint64_t) * (size_t)samples);
      uint64_t first_ns = 0;
      for (int s = 0; s < samples && WasmEdge_ResultOK(r); s++) {
        uint64_t t0 = now_ns();
        for (int k = 0; k < repeat && WasmEdge_ResultOK(r); k++) {
          r = WasmEdge_VMExecute(vm, fn_name, params, (uint32_t)argc_n, returns, 1);
        }
        uint64_t dt = now_ns() - t0;
        if (s == 0) first_ns = dt;
        s_ns[s] = dt;
      }
      WasmEdge_StringDelete(fn_name);
      if (!WasmEdge_ResultOK(r)) {
        printf("{\"ok\":false,\"status\":\"failed\",\"error\":\"%s\"}\n", WasmEdge_ResultGetMessage(r));
      } else {
        uint64_t out_v = WasmEdge_ValTypeIsI64(returns[0].Type)
                             ? (uint64_t)WasmEdge_ValueGetI64(returns[0])
                             : (uint32_t)WasmEdge_ValueGetI32(returns[0]);
        printf("{\"ok\":true,\"first_ns\":%llu,\"samples_ns\":[", (unsigned long long)first_ns);
        for (int s = 0; s < samples; s++) printf("%s%llu", s ? "," : "", (unsigned long long)s_ns[s]);
        printf("],\"rss_bytes\":%llu,\"results\":[\"%llu\"]}\n",
               (unsigned long long)max_rss_bytes(), (unsigned long long)out_v);
      }
      free(s_ns);
    } else if (strcmp(op, "drop") == 0) {
      printf("{\"ok\":true}\n");
    } else if (strcmp(op, "quit") == 0) {
      printf("{\"ok\":true}\n"); fflush(stdout); break;
    }
    fflush(stdout);
  }
  WasmEdge_VMDelete(vm);
  WasmEdge_ConfigureDelete(conf);
  return 0;
}
