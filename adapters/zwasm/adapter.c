/* Minimal C99 NDJSON-over-stdio adapter for Zwasm (libzwasm.a). */
#include <stdio.h>
#include <stdlib.h>
#include <stdint.h>
#include <string.h>
#include <time.h>
#include <sys/resource.h>
#include "wasm.h"
#include "zwasm.h"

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

static wasm_trap_t *host_add_cb(const wasm_val_vec_t *args, wasm_val_vec_t *results) {
  results->data[0].kind = WASM_I32;
  results->data[0].of.i32 = args->data[0].of.i32 + args->data[1].of.i32;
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

int main(int argc, char **argv) {
  const char *backend = "interpreter";
  for (int i = 1; i < argc; i++) {
    if (strncmp(argv[i], "--backend=", 10) == 0) backend = argv[i] + 10;
  }
  uint8_t engine_kind = (strcmp(backend, "jit") == 0) ? ZWASM_ENGINE_JIT : ZWASM_ENGINE_INTERP;
  const char *kind_str = (strcmp(backend, "jit") == 0) ? "jit" : "interpreter";

  wasm_engine_t *engine = wasm_engine_new();
  wasm_store_t *store = wasm_store_new(engine);
  wasm_module_t *mod = NULL;
  wasm_instance_t *inst = NULL;

  char line[65536];
  while (fgets(line, sizeof(line), stdin)) {
    char op[32] = {0};
    if (!json_str(line, "op", op, sizeof(op))) continue;

    if (strcmp(op, "info") == 0) {
      printf("{\"ok\":true,\"id\":\"zwasm\",\"version\":\"%s\",\"backend\":\"%s\",\"kind\":\"%s\",\"rss_bytes\":%llu,\"capabilities\":[\"compile\",\"instantiate\",\"call\",\"host_call\"]}\n",
             zwasm_version(), backend, kind_str, (unsigned long long)max_rss_bytes());
    } else if (strcmp(op, "compile") == 0) {
      char path[4096] = {0};
      json_str(line, "path", path, sizeof(path));
      FILE *f = fopen(path, "rb");
      if (!f) { printf("{\"ok\":false,\"status\":\"failed\",\"error\":\"cannot open wasm\"}\n"); fflush(stdout); continue; }
      fseek(f, 0, SEEK_END); long sz = ftell(f); fseek(f, 0, SEEK_SET);
      wasm_byte_vec_t bytes;
      wasm_byte_vec_new_uninitialized(&bytes, (size_t)sz);
      size_t nread = fread(bytes.data, 1, (size_t)sz, f); fclose(f);
      bytes.size = nread;
      if (mod) { wasm_module_delete(mod); mod = NULL; }
      uint64_t t0 = now_ns();
      mod = wasm_module_new(store, &bytes);
      uint64_t dt = now_ns() - t0;
      wasm_byte_vec_delete(&bytes);
      if (!mod) printf("{\"ok\":false,\"status\":\"failed\",\"error\":\"module compile failed\"}\n");
      else printf("{\"ok\":true,\"module_id\":\"m1\",\"time_ns\":%llu,\"rss_bytes\":%llu}\n",
                  (unsigned long long)dt, (unsigned long long)max_rss_bytes());
    } else if (strcmp(op, "instantiate") == 0) {
      if (!mod) { printf("{\"ok\":false,\"status\":\"failed\",\"error\":\"unknown module\"}\n"); fflush(stdout); continue; }
      if (inst) { wasm_instance_delete(inst); inst = NULL; }
      char imp[64] = {0};
      json_str(line, "imports", imp, sizeof(imp));
      wasm_extern_vec_t imports = WASM_EMPTY_VEC;
      wasm_func_t *hfn = NULL;
      if (strcmp(imp, "host_bench") == 0) {
        wasm_valtype_vec_t ps, rs;
        wasm_valtype_t *p_arr[2] = { wasm_valtype_new_i32(), wasm_valtype_new_i32() };
        wasm_valtype_t *r_arr[1] = { wasm_valtype_new_i32() };
        wasm_valtype_vec_new(&ps, 2, p_arr);
        wasm_valtype_vec_new(&rs, 1, r_arr);
        wasm_functype_t *ft = wasm_functype_new(&ps, &rs);
        hfn = wasm_func_new(store, ft, host_add_cb);
        wasm_functype_delete(ft);
        wasm_extern_t *e_arr[1] = { wasm_func_as_extern(hfn) };
        wasm_extern_vec_new(&imports, 1, e_arr);
      }
      wasm_trap_t *trap = NULL;
      uint64_t t0 = now_ns();
      inst = zwasm_instance_new_ex(store, mod, &imports, &trap, engine_kind);
      uint64_t dt = now_ns() - t0;
      if (imports.size > 0) wasm_extern_vec_delete(&imports);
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
      wasm_exporttype_vec_t exptypes;
      wasm_module_exports(mod, &exptypes);
      wasm_extern_vec_t exps;
      wasm_instance_exports(inst, &exps);
      wasm_func_t *fn = NULL;
      for (size_t i = 0; i < exptypes.size && i < exps.size; i++) {
        const wasm_name_t *nm = wasm_exporttype_name(exptypes.data[i]);
        if (nm->size == strlen(exp_name) && memcmp(nm->data, exp_name, nm->size) == 0) {
          fn = wasm_extern_as_func(exps.data[i]);
          break;
        }
      }
      if (!fn) {
        wasm_exporttype_vec_delete(&exptypes);
        wasm_extern_vec_delete(&exps);
        printf("{\"ok\":false,\"status\":\"failed\",\"error\":\"export not found\"}\n");
        fflush(stdout);
        continue;
      }
      wasm_functype_t *ft = wasm_func_type(fn);
      const wasm_valtype_vec_t *pt = wasm_functype_params(ft);
      const wasm_valtype_vec_t *rt = wasm_functype_results(ft);
      uint64_t raw_args[16] = {0};
      json_args(line, raw_args, 16);
      wasm_val_vec_t args_v, res_v;
      wasm_val_vec_new_uninitialized(&args_v, pt->size);
      wasm_val_vec_new_uninitialized(&res_v, rt->size);
      for (size_t i = 0; i < pt->size; i++) {
        wasm_valkind_t k = wasm_valtype_kind(pt->data[i]);
        args_v.data[i].kind = k;
        if (k == WASM_I32) args_v.data[i].of.i32 = (int32_t)raw_args[i];
        else if (k == WASM_I64) args_v.data[i].of.i64 = (int64_t)raw_args[i];
        else if (k == WASM_F32) { uint32_t u = (uint32_t)raw_args[i]; memcpy(&args_v.data[i].of.f32, &u, 4); }
        else if (k == WASM_F64) { memcpy(&args_v.data[i].of.f64, &raw_args[i], 8); }
      }
      int samples = (int)json_int(line, "samples", 1); if (samples < 1) samples = 1;
      int warmup = (int)json_int(line, "warmup", 0); if (warmup < 0) warmup = 0;
      int repeat = (int)json_int(line, "repeat", 1); if (repeat < 1) repeat = 1;
      int failed = 0;
      for (int w = 0; w < warmup; w++) {
        wasm_trap_t *t = wasm_func_call(fn, &args_v, &res_v);
        if (t) { wasm_trap_delete(t); failed = 1; break; }
      }
      uint64_t *times = (uint64_t *)calloc((size_t)samples, sizeof(uint64_t));
      for (int s = 0; s < samples && !failed; s++) {
        uint64_t t0 = now_ns();
        for (int r = 0; r < repeat; r++) {
          wasm_trap_t *t = wasm_func_call(fn, &args_v, &res_v);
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
        for (size_t i = 0; i < res_v.size; i++) {
          uint64_t v = 0;
          if (res_v.data[i].kind == WASM_I32) v = (uint32_t)res_v.data[i].of.i32;
          else if (res_v.data[i].kind == WASM_I64) v = (uint64_t)res_v.data[i].of.i64;
          else if (res_v.data[i].kind == WASM_F32) { uint32_t u = 0; memcpy(&u, &res_v.data[i].of.f32, 4); v = u; }
          else if (res_v.data[i].kind == WASM_F64) { memcpy(&v, &res_v.data[i].of.f64, 8); }
          printf("%s\"%llu\"", i ? "," : "", (unsigned long long)v);
        }
        printf("]}\n");
      }
      free(times);
      wasm_val_vec_delete(&args_v);
      wasm_val_vec_delete(&res_v);
      wasm_functype_delete(ft);
      wasm_exporttype_vec_delete(&exptypes);
      wasm_extern_vec_delete(&exps);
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
  wasm_engine_delete(engine);
  return 0;
}
