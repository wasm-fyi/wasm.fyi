/* Minimal C NDJSON-over-stdio adapter for WAMR (libvmlib). */
#include <stdio.h>
#include <stdlib.h>
#include <stdint.h>
#include <string.h>
#include <time.h>
#include <sys/resource.h>
#include "wasm_export.h"

static uint64_t now_ns(void) {
  struct timespec ts;
  clock_gettime(CLOCK_MONOTONIC, &ts);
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

static int32_t host_id_native(wasm_exec_env_t exec_env, int32_t x) {
  (void)exec_env;
  return x;
}

static int32_t host_add_native(wasm_exec_env_t exec_env, int32_t a, int32_t b) {
  (void)exec_env;
  return a + b;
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

static int json_args(const char *line, uint32_t *args, int max_args) {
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
    args[n++] = (uint32_t)strtoull(p, &end, 10);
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

  RuntimeInitArgs init_args;
  memset(&init_args, 0, sizeof(init_args));
  init_args.mem_alloc_type = Alloc_With_System_Allocator;
  init_args.running_mode = (strcmp(backend, "fast-jit") == 0) ? Mode_Fast_JIT : Mode_Interp;
  static NativeSymbol ns[] = {
    { "host_id", (void *)host_id_native, "(i)i", NULL },
    { "host_add", (void *)host_add_native, "(ii)i", NULL }
  };
  init_args.native_module_name = "env";
  init_args.n_native_symbols = 2;
  init_args.native_symbols = ns;

  if (!wasm_runtime_full_init(&init_args)) {
    fprintf(stderr, "wamr init failed\n");
    return 1;
  }

  wasm_module_t mod = NULL;
  wasm_module_inst_t inst = NULL;
  wasm_exec_env_t exec_env = NULL;
  uint8_t *wasm_buf = NULL;
  char errbuf[256];

  char line[65536];
  while (fgets(line, sizeof(line), stdin)) {
    char op[32] = {0};
    if (!json_str(line, "op", op, sizeof(op))) continue;

    if (strcmp(op, "info") == 0) {
      printf("{\"ok\":true,\"id\":\"wamr\",\"version\":\"2.4.6\",\"backend\":\"%s\",\"kind\":\"interpreter\",\"rss_bytes\":%llu,\"capabilities\":[\"compile\",\"instantiate\",\"call\",\"host_call\"]}\n",
             backend, (unsigned long long)max_rss_bytes());
    } else if (strcmp(op, "compile") == 0) {
      char path[4096] = {0};
      json_str(line, "path", path, sizeof(path));
      FILE *f = fopen(path, "rb");
      if (!f) { printf("{\"ok\":false,\"status\":\"failed\",\"error\":\"cannot open wasm\"}\n"); fflush(stdout); continue; }
      fseek(f, 0, SEEK_END); long sz = ftell(f); fseek(f, 0, SEEK_SET);
      free(wasm_buf); wasm_buf = (uint8_t *)malloc((size_t)sz);
      size_t nread = fread(wasm_buf, 1, (size_t)sz, f); fclose(f);
      if (mod) { wasm_runtime_unload(mod); mod = NULL; }
      uint64_t t0 = now_ns();
      mod = wasm_runtime_load(wasm_buf, (uint32_t)nread, errbuf, sizeof(errbuf));
      uint64_t dt = now_ns() - t0;
      if (!mod) printf("{\"ok\":false,\"status\":\"failed\",\"error\":\"%s\"}\n", errbuf);
      else printf("{\"ok\":true,\"module_id\":\"m1\",\"time_ns\":%llu,\"rss_bytes\":%llu}\n",
                  (unsigned long long)dt, (unsigned long long)max_rss_bytes());
    } else if (strcmp(op, "instantiate") == 0) {
      if (exec_env) { wasm_runtime_destroy_exec_env(exec_env); exec_env = NULL; }
      if (inst) { wasm_runtime_deinstantiate(inst); inst = NULL; }
      uint64_t t0 = now_ns();
      inst = wasm_runtime_instantiate(mod, 65536, 65536, errbuf, sizeof(errbuf));
      if (inst) exec_env = wasm_runtime_create_exec_env(inst, 65536);
      uint64_t dt = now_ns() - t0;
      if (!inst || !exec_env) printf("{\"ok\":false,\"status\":\"failed\",\"error\":\"%s\"}\n", errbuf);
      else printf("{\"ok\":true,\"instance_id\":\"i1\",\"time_ns\":%llu,\"rss_bytes\":%llu}\n",
                  (unsigned long long)dt, (unsigned long long)max_rss_bytes());
    } else if (strcmp(op, "call") == 0) {
      char exp[256] = {0};
      json_str(line, "export", exp, sizeof(exp));
      int samples = (int)json_int(line, "samples", 1); if (samples < 1) samples = 1;
      int warmup = (int)json_int(line, "warmup", 0);
      int repeat = (int)json_int(line, "repeat", 1); if (repeat < 1) repeat = 1;
      uint32_t raw_args[8] = {0};
      int argc_n = json_args(line, raw_args, 8);
      wasm_function_inst_t fn = wasm_runtime_lookup_function(inst, exp);
      if (!fn) { printf("{\"ok\":false,\"status\":\"failed\",\"error\":\"export not found\"}\n"); fflush(stdout); continue; }
      uint32_t argv_buf[8];
      bool ok = true;
      for (int w = 0; w < warmup && ok; w++) {
        memcpy(argv_buf, raw_args, sizeof(argv_buf));
        ok = wasm_runtime_call_wasm(exec_env, fn, (uint32_t)argc_n, argv_buf);
      }
      uint64_t *s_ns = (uint64_t *)malloc(sizeof(uint64_t) * (size_t)samples);
      uint64_t first_ns = 0;
      for (int s = 0; s < samples && ok; s++) {
        uint64_t t0 = now_ns();
        for (int k = 0; k < repeat && ok; k++) {
          memcpy(argv_buf, raw_args, sizeof(argv_buf));
          ok = wasm_runtime_call_wasm(exec_env, fn, (uint32_t)argc_n, argv_buf);
        }
        uint64_t dt = now_ns() - t0;
        if (s == 0) first_ns = dt;
        s_ns[s] = dt;
      }
      if (!ok) {
        const char *exc = wasm_runtime_get_exception(inst);
        printf("{\"ok\":false,\"status\":\"failed\",\"error\":\"%s\"}\n", exc ? exc : "trap");
      } else {
        uint64_t res = argv_buf[0];
        if (wasm_func_get_result_count(fn, inst) > 0) {
          wasm_valkind_t kinds[4];
          wasm_func_get_result_types(fn, inst, kinds);
          if (kinds[0] == WASM_I64) res = ((uint64_t)argv_buf[1] << 32) | argv_buf[0];
        }
        printf("{\"ok\":true,\"first_ns\":%llu,\"samples_ns\":[", (unsigned long long)first_ns);
        for (int s = 0; s < samples; s++) printf("%s%llu", s ? "," : "", (unsigned long long)s_ns[s]);
        printf("],\"rss_bytes\":%llu,\"results\":[\"%llu\"]}\n",
               (unsigned long long)max_rss_bytes(), (unsigned long long)res);
      }
      free(s_ns);
    } else if (strcmp(op, "drop") == 0) {
      printf("{\"ok\":true}\n");
    } else if (strcmp(op, "quit") == 0) {
      printf("{\"ok\":true}\n"); fflush(stdout); break;
    }
    fflush(stdout);
  }
  if (exec_env) wasm_runtime_destroy_exec_env(exec_env);
  if (inst) wasm_runtime_deinstantiate(inst);
  if (mod) wasm_runtime_unload(mod);
  wasm_runtime_destroy();
  free(wasm_buf);
  return 0;
}
