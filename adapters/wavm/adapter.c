/* Native C99 NDJSON-over-stdio adapter for WAVM (libWAVM via wavm-c.h). */
#include <stdio.h>
#include <stdlib.h>
#include <stdint.h>
#include <string.h>
#include <time.h>
#include <sys/resource.h>
#include "WAVM/wavm-c/wavm-c.h"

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

static wasm_trap_t *host_add_cb(const wasm_val_t args[], wasm_val_t results[]) {
  results[0].i32 = args[0].i32 + args[1].i32;
  return NULL;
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

int main(void) {
  wasm_engine_t *engine = wasm_engine_new();
  wasm_compartment_t *compartment = wasm_compartment_new(engine, "wasmfyi");
  wasm_store_t *store = wasm_store_new(compartment, "wasmfyi");
  wasm_module_t *mod = NULL;
  wasm_instance_t *inst = NULL;

  char line[65536];
  while (fgets(line, sizeof(line), stdin)) {
    char op[32] = {0};
    if (!json_str(line, "op", op, sizeof(op))) continue;

    if (strcmp(op, "info") == 0) {
      printf("{\"ok\":true,\"id\":\"wavm\",\"version\":\"0.0.0-prerelease\",\"backend\":\"llvm-jit\",\"kind\":\"jit\",\"rss_bytes\":%llu,\"capabilities\":[\"compile\",\"instantiate\",\"call\",\"host_call\"]}\n",
             (unsigned long long)max_rss_bytes());
    } else if (strcmp(op, "compile") == 0) {
      char path[4096] = {0};
      json_str(line, "path", path, sizeof(path));
      FILE *f = fopen(path, "rb");
      if (!f) { printf("{\"ok\":false,\"status\":\"failed\",\"error\":\"cannot open wasm\"}\n"); fflush(stdout); continue; }
      fseek(f, 0, SEEK_END); long sz = ftell(f); fseek(f, 0, SEEK_SET);
      char *buf = (char *)malloc((size_t)sz);
      size_t nread = fread(buf, 1, (size_t)sz, f); fclose(f);
      if (mod) { wasm_module_delete(mod); mod = NULL; }
      uint64_t t0 = now_ns();
      mod = wasm_module_new(engine, buf, nread);
      uint64_t dt = now_ns() - t0;
      free(buf);
      if (!mod) printf("{\"ok\":false,\"status\":\"failed\",\"error\":\"module compile failed\"}\n");
      else printf("{\"ok\":true,\"module_id\":\"m1\",\"time_ns\":%llu,\"rss_bytes\":%llu}\n",
                  (unsigned long long)dt, (unsigned long long)max_rss_bytes());
    } else if (strcmp(op, "instantiate") == 0) {
      if (!mod) { printf("{\"ok\":false,\"status\":\"failed\",\"error\":\"unknown module\"}\n"); fflush(stdout); continue; }
      if (inst) { wasm_instance_delete(inst); inst = NULL; }
      char imp[64] = {0};
      json_str(line, "imports", imp, sizeof(imp));
      const wasm_extern_t *imp_arr[1] = { NULL };
      wasm_func_t *hfn = NULL;
      if (strcmp(imp, "host_bench") == 0) {
        wasm_valtype_t *p_arr[2] = { wasm_valtype_new_i32(), wasm_valtype_new_i32() };
        wasm_valtype_t *r_arr[1] = { wasm_valtype_new_i32() };
        wasm_functype_t *ft = wasm_functype_new(p_arr, 2, r_arr, 1);
        hfn = wasm_func_new(compartment, ft, host_add_cb, "host_add");
        wasm_functype_delete(ft);
        imp_arr[0] = wasm_func_as_extern(hfn);
      }
      wasm_trap_t *trap = NULL;
      uint64_t t0 = now_ns();
      inst = wasm_instance_new(store, mod, imp_arr, &trap, "mod");
      uint64_t dt = now_ns() - t0;
      if (hfn) wasm_func_delete(hfn);
      if (!inst || trap) {
        if (trap) wasm_trap_delete(trap);
        printf("{\"ok\":false,\"status\":\"failed\",\"error\":\"instantiate failed\"}\n");
      } else {
        printf("{\"ok\":true,\"instance_id\":\"i1\",\"time_ns\":%llu,\"rss_bytes\":%llu}\n",
               (unsigned long long)dt, (unsigned long long)max_rss_bytes());
      }
    } else if (strcmp(op, "call") == 0) {
      if (!inst || !mod) { printf("{\"ok\":false,\"status\":\"failed\",\"error\":\"unknown instance\"}\n"); fflush(stdout); continue; }
      char exp_name[256] = {0};
      json_str(line, "export", exp_name, sizeof(exp_name));
      size_t n_exp = wasm_module_num_exports(mod);
      wasm_func_t *fn = NULL;
      for (size_t i = 0; i < n_exp; i++) {
        wasm_export_t ex;
        wasm_module_export(mod, i, &ex);
        if (ex.num_name_bytes == strlen(exp_name) && memcmp(ex.name, exp_name, ex.num_name_bytes) == 0) {
          wasm_extern_t *ext = wasm_instance_export(inst, i);
          if (ext) fn = wasm_extern_as_func(ext);
          break;
        }
      }
      if (!fn) {
        printf("{\"ok\":false,\"status\":\"failed\",\"error\":\"export not found\"}\n");
        fflush(stdout);
        continue;
      }
      wasm_functype_t *ft = wasm_func_type(fn);
      size_t n_params = wasm_functype_num_params(ft);
      size_t n_results = wasm_functype_num_results(ft);
      uint64_t raw_args[16] = {0};
      json_args(line, raw_args, 16);
      wasm_val_t args_v[16];
      wasm_val_t res_v[16];
      memset(args_v, 0, sizeof(args_v));
      memset(res_v, 0, sizeof(res_v));
      for (size_t i = 0; i < n_params && i < 16; i++) {
        wasm_valkind_t k = wasm_valtype_kind(wasm_functype_param(ft, i));
        if (k == WASM_I32) args_v[i].i32 = (int32_t)raw_args[i];
        else if (k == WASM_I64) args_v[i].i64 = (int64_t)raw_args[i];
        else if (k == WASM_F32) { uint32_t u = (uint32_t)raw_args[i]; memcpy(&args_v[i].f32, &u, 4); }
        else if (k == WASM_F64) { memcpy(&args_v[i].f64, &raw_args[i], 8); }
      }
      int samples = (int)json_int(line, "samples", 1); if (samples < 1) samples = 1;
      int warmup = (int)json_int(line, "warmup", 0); if (warmup < 0) warmup = 0;
      int repeat = (int)json_int(line, "repeat", 1); if (repeat < 1) repeat = 1;
      int failed = 0;
      for (int w = 0; w < warmup; w++) {
        wasm_trap_t *t = wasm_func_call(store, fn, args_v, res_v);
        if (t) { wasm_trap_delete(t); failed = 1; break; }
      }
      uint64_t *times = (uint64_t *)calloc((size_t)samples, sizeof(uint64_t));
      for (int s = 0; s < samples && !failed; s++) {
        uint64_t t0 = now_ns();
        for (int r = 0; r < repeat; r++) {
          wasm_trap_t *t = wasm_func_call(store, fn, args_v, res_v);
          if (t) { wasm_trap_delete(t); failed = 1; break; }
        }
        times[s] = now_ns() - t0;
      }
      if (failed) {
        printf("{\"ok\":false,\"status\":\"failed\",\"error\":\"trap during call\"}\n");
      } else {
        printf("{\"ok\":true,\"first_ns\":%llu,\"samples_ns\":[", (unsigned long long)times[0]);
        for (int s = 0; s < samples; s++) printf("%s%llu", s ? "," : "", (unsigned long long)times[s]);
        printf("],\"rss_bytes\":%llu,\"results\":[", (unsigned long long)max_rss_bytes());
        for (size_t i = 0; i < n_results && i < 16; i++) {
          wasm_valkind_t k = wasm_valtype_kind(wasm_functype_result(ft, i));
          uint64_t v = 0;
          if (k == WASM_I32) v = (uint32_t)res_v[i].i32;
          else if (k == WASM_I64) v = (uint64_t)res_v[i].i64;
          else if (k == WASM_F32) { uint32_t u = 0; memcpy(&u, &res_v[i].f32, 4); v = u; }
          else if (k == WASM_F64) { memcpy(&v, &res_v[i].f64, 8); }
          printf("%s\"%llu\"", i ? "," : "", (unsigned long long)v);
        }
        printf("]}\n");
      }
      free(times);
      wasm_functype_delete(ft);
    } else if (strcmp(op, "drop") == 0) {
      if (inst) { wasm_instance_delete(inst); inst = NULL; }
      if (mod) { wasm_module_delete(mod); mod = NULL; }
      printf("{\"ok\":true}\n");
    } else if (strcmp(op, "quit") == 0) {
      printf("{\"ok\":true}\n");
      fflush(stdout);
      break;
    }
    fflush(stdout);
  }
  if (inst) wasm_instance_delete(inst);
  if (mod) wasm_module_delete(mod);
  wasm_store_delete(store);
  wasm_compartment_delete(compartment);
  wasm_engine_delete(engine);
  return 0;
}
