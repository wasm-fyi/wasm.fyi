/* Ultra-low-RSS C99 NDJSON-over-stdio adapter for wasm3. */
#include <stdio.h>
#include <stdlib.h>
#include <stdint.h>
#include <string.h>
#include <time.h>
#include <sys/resource.h>
#include "wasm3.h"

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

m3ApiRawFunction(host_id_fn) {
  m3ApiReturnType(uint32_t);
  m3ApiGetArg(uint32_t, x);
  m3ApiReturn(x);
}

m3ApiRawFunction(host_add_fn) {
  m3ApiReturnType(uint32_t);
  m3ApiGetArg(uint32_t, a);
  m3ApiGetArg(uint32_t, b);
  m3ApiReturn(a + b);
}

static int json_str(const char *line, const char *key, char *out, size_t out_sz) {
  char pat[64];
  snprintf(pat, sizeof(pat), "\"%s\":\"", key);
  const char *p = strstr(line, pat);
  if (!p) {
    snprintf(pat, sizeof(pat), "\"%s\": \"", key);
    p = strstr(line, pat);
  }
  if (!p) return 0;
  p += strlen(pat);
  size_t i = 0;
  while (*p && *p != '"' && i + 1 < out_sz) {
    if (*p == '\\' && p[1]) p++;
    out[i++] = *p++;
  }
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
  IM3Environment env = m3_NewEnvironment();
  IM3Runtime rt = NULL;
  IM3Module mod = NULL;
  uint8_t *wasm_buf = NULL;
  size_t wasm_len = 0;

  char line[65536];
  while (fgets(line, sizeof(line), stdin)) {
    char op[32] = {0};
    if (!json_str(line, "op", op, sizeof(op))) continue;

    if (strcmp(op, "info") == 0) {
      printf("{\"ok\":true,\"id\":\"wasm3\",\"version\":\"0.9.0\",\"backend\":\"interpreter\",\"kind\":\"interpreter\",\"rss_bytes\":%llu,\"capabilities\":[\"compile\",\"instantiate\",\"call\",\"host_call\"]}\n",
             (unsigned long long)max_rss_bytes());
    } else if (strcmp(op, "compile") == 0) {
      char path[4096] = {0};
      json_str(line, "path", path, sizeof(path));
      FILE *f = fopen(path, "rb");
      if (!f) {
        printf("{\"ok\":false,\"status\":\"failed\",\"error\":\"cannot open wasm\"}\n");
        fflush(stdout);
        continue;
      }
      fseek(f, 0, SEEK_END);
      long sz = ftell(f);
      fseek(f, 0, SEEK_SET);
      free(wasm_buf);
      wasm_buf = (uint8_t *)malloc((size_t)sz);
      wasm_len = fread(wasm_buf, 1, (size_t)sz, f);
      fclose(f);

      uint64_t t0 = now_ns();
      M3Result r = m3_ParseModule(env, &mod, wasm_buf, (uint32_t)wasm_len);
      uint64_t dt = now_ns() - t0;
      if (r) {
        printf("{\"ok\":false,\"status\":\"failed\",\"error\":\"%s\"}\n", r);
      } else {
        printf("{\"ok\":true,\"module_id\":\"m1\",\"time_ns\":%llu,\"rss_bytes\":%llu}\n",
               (unsigned long long)dt, (unsigned long long)max_rss_bytes());
      }
    } else if (strcmp(op, "instantiate") == 0) {
      char imports[64] = {0};
      json_str(line, "imports", imports, sizeof(imports));
      if (rt) m3_FreeRuntime(rt);
      rt = m3_NewRuntime(env, 1024 * 1024, NULL);
      uint64_t t0 = now_ns();
      M3Result r = m3_LoadModule(rt, mod);
      if (!r && strcmp(imports, "host_bench") == 0) {
        r = m3_LinkRawFunction(mod, "env", "host_id", "i(i)", &host_id_fn);
        if (r == m3Err_functionLookupFailed) {
          r = m3_LinkRawFunction(mod, "env", "host_add", "i(ii)", &host_add_fn);
        }
      }
      uint64_t dt = now_ns() - t0;
      if (r) {
        printf("{\"ok\":false,\"status\":\"failed\",\"error\":\"%s\"}\n", r);
      } else {
        printf("{\"ok\":true,\"instance_id\":\"i1\",\"time_ns\":%llu,\"rss_bytes\":%llu}\n",
               (unsigned long long)dt, (unsigned long long)max_rss_bytes());
      }
    } else if (strcmp(op, "call") == 0) {
      char exp[256] = {0};
      json_str(line, "export", exp, sizeof(exp));
      int samples = (int)json_int(line, "samples", 1);
      if (samples < 1) samples = 1;
      int warmup = (int)json_int(line, "warmup", 0);
      int repeat = (int)json_int(line, "repeat", 1);
      if (repeat < 1) repeat = 1;
      uint64_t raw_args[8] = {0};
      int argc = json_args(line, raw_args, 8);
      const void *argptrs[8];
      for (int i = 0; i < argc; i++) argptrs[i] = &raw_args[i];

      IM3Function fn = NULL;
      M3Result r = m3_FindFunction(&fn, rt, exp);
      if (r || !fn) {
        printf("{\"ok\":false,\"status\":\"failed\",\"error\":\"export not found\"}\n");
        fflush(stdout);
        continue;
      }

      uint64_t ret_val = 0;
      const void *retptrs[1] = { &ret_val };
      for (int w = 0; w < warmup && !r; w++) {
        r = m3_Call(fn, (uint32_t)argc, argptrs);
      }
      if (r) {
        printf("{\"ok\":false,\"status\":\"failed\",\"error\":\"%s\"}\n", r);
        fflush(stdout);
        continue;
      }

      uint64_t *s_ns = (uint64_t *)malloc(sizeof(uint64_t) * (size_t)samples);
      uint64_t first_ns = 0;
      for (int s = 0; s < samples && !r; s++) {
        uint64_t t0 = now_ns();
        for (int k = 0; k < repeat && !r; k++) {
          r = m3_Call(fn, (uint32_t)argc, argptrs);
        }
        uint64_t dt = now_ns() - t0;
        if (s == 0) first_ns = dt;
        s_ns[s] = dt;
      }
      if (!r && m3_GetRetCount(fn) > 0) {
        r = m3_GetResults(fn, 1, retptrs);
      }
      if (r) {
        printf("{\"ok\":false,\"status\":\"failed\",\"error\":\"%s\"}\n", r);
      } else {
        uint32_t ret_count = m3_GetRetCount(fn);
        if (ret_count > 0 && m3_GetRetType(fn, 0) == c_m3Type_i32) {
          ret_val = (uint32_t)ret_val;
        }
        printf("{\"ok\":true,\"first_ns\":%llu,\"samples_ns\":[", (unsigned long long)first_ns);
        for (int s = 0; s < samples; s++) {
          printf("%s%llu", s ? "," : "", (unsigned long long)s_ns[s]);
        }
        printf("],\"rss_bytes\":%llu,\"results\":[\"%llu\"]}\n",
               (unsigned long long)max_rss_bytes(), (unsigned long long)ret_val);
      }
      free(s_ns);
    } else if (strcmp(op, "drop") == 0) {
      printf("{\"ok\":true}\n");
    } else if (strcmp(op, "quit") == 0) {
      printf("{\"ok\":true}\n");
      fflush(stdout);
      break;
    }
    fflush(stdout);
  }
  if (rt) m3_FreeRuntime(rt);
  if (env) m3_FreeEnvironment(env);
  free(wasm_buf);
  return 0;
}
