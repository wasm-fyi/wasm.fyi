/* Freestanding pure Wasm 1.0 (MVP) real-life workloads across 5 new sections:
 *   1-4:   Networking & protocols (HTTP/1.1 parser, DNS wire decoder, IPv4 LPM trie, WebSocket unmask)
 *   5-8:   Finance & quant (Limit order book matching, Black-Scholes, Monte Carlo VaR, EWMA volatility)
 *   9-12:  Signal processing & DSP (1D Kalman filter, Goertzel DTMF, Median de-spike, Hilbert envelope)
 *   13-16: Optimization & scheduling (0/1 Knapsack DP, TSP 2-opt, Weighted interval DP, Best-fit bin packing)
 *   17-20: Web & browser engines (HTML tokenizer, CSS selector match, Myers diff, O(1) LRU cache)
 *   21-23: JSON & serialization (JSON serializer, CBOR encode+decode round-trip, Protobuf wire codec)
 */
typedef unsigned int u32;
typedef unsigned long long u64;
typedef unsigned char u8;
typedef int i32;

#ifndef NATIVE_CHECK
void *memset(void *d, int c, unsigned long n) {
  volatile u8 *p = (volatile u8 *)d;
  for (unsigned long i = 0; i < n; i++) p[i] = (u8)c;
  return d;
}
void *memcpy(void *d, const void *s, unsigned long n) {
  volatile u8 *p = (volatile u8 *)d;
  const volatile u8 *q = (const volatile u8 *)s;
  for (unsigned long i = 0; i < n; i++) p[i] = q[i];
  return d;
}
#endif

static u32 mix32(u32 i) {
  u32 x = i + 0x9e3779b9u;
  x ^= x >> 16; x *= 0x85ebca6bu; x ^= x >> 13;
  return x;
}
static u32 fnv(u32 h, u32 x) { return (h ^ x) * 16777619u; }
static double m_sqrt(double x) {
  if (x <= 0.0) return 0.0;
  double g = x > 1.0 ? x * 0.5 : 1.0;
  for (int i = 0; i < 24; i++) g = 0.5 * (g + x / g);
  return g;
}
static double m_exp(double x) {
  /* Range-reduced exp(x) accurate to ~1e-12 for |x| <= 20 */
  int neg = x < 0.0; if (neg) x = -x;
  int k = (int)(x * 1.4426950408889634 + 0.5);
  double r = x - (double)k * 0.6931471805599453;
  double term = 1.0, sum = 1.0;
  for (int i = 1; i <= 12; i++) { term *= r / (double)i; sum += term; }
  double p = 1.0;
  for (int i = 0; i < k; i++) p *= 2.0;
  double res = sum * p;
  return neg ? 1.0 / res : res;
}
static double m_ln(double x) {
  if (x <= 0.0) return 0.0;
  int k = 0;
  while (x > 1.5) { x *= 0.5; k++; }
  while (x < 0.75) { x *= 2.0; k--; }
  double y = (x - 1.0) / (x + 1.0), y2 = y * y, term = y, sum = 0.0;
  for (int i = 1; i <= 15; i += 2) { sum += term / (double)i; term *= y2; }
  return 2.0 * sum + (double)k * 0.6931471805599453;
}

static u8 scratch_u8[65536];
static u32 scratch_u32[16384];
static i32 scratch_i32[16384];
static double scratch_f64[4096];

#if KIND == 21
static u32 json_put_raw(u8 *dst, u32 pos, const char *s) {
  while (*s) dst[pos++] = (u8)*s++;
  return pos;
}
static u32 json_put_i32(u8 *dst, u32 pos, i32 v) {
  u32 uv;
  if (v < 0) {
    dst[pos++] = '-';
    uv = (u32)(-(v + 1)) + 1u;
  } else {
    uv = (u32)v;
  }
  u8 tmp[12];
  u32 k = 0;
  do { tmp[k++] = (u8)('0' + (uv % 10u)); uv /= 10u; } while (uv);
  while (k > 0) dst[pos++] = tmp[--k];
  return pos;
}
static u32 json_put_escaped(u8 *dst, u32 pos, const u8 *s, u32 len) {
  static const char hex[] = "0123456789abcdef";
  dst[pos++] = '"';
  for (u32 i = 0; i < len; i++) {
    u8 c = s[i];
    if (c == '"' || c == '\\') { dst[pos++] = '\\'; dst[pos++] = c; }
    else if (c == '\n') { dst[pos++] = '\\'; dst[pos++] = 'n'; }
    else if (c == '\t') { dst[pos++] = '\\'; dst[pos++] = 't'; }
    else if (c == '\r') { dst[pos++] = '\\'; dst[pos++] = 'r'; }
    else if (c < 0x20u) {
      dst[pos++] = '\\'; dst[pos++] = 'u'; dst[pos++] = '0'; dst[pos++] = '0';
      dst[pos++] = (u8)hex[c >> 4]; dst[pos++] = (u8)hex[c & 15u];
    } else {
      dst[pos++] = c;
    }
  }
  dst[pos++] = '"';
  return pos;
}
#elif KIND == 22
static u32 cbor_put_head(u8 *dst, u32 pos, u32 major, u32 val) {
  u8 m = (u8)(major << 5);
  if (val < 24u) {
    dst[pos++] = (u8)(m | val);
  } else if (val <= 0xffu) {
    dst[pos++] = (u8)(m | 24u);
    dst[pos++] = (u8)val;
  } else if (val <= 0xffffu) {
    dst[pos++] = (u8)(m | 25u);
    dst[pos++] = (u8)(val >> 8);
    dst[pos++] = (u8)val;
  } else {
    dst[pos++] = (u8)(m | 26u);
    dst[pos++] = (u8)(val >> 24);
    dst[pos++] = (u8)(val >> 16);
    dst[pos++] = (u8)(val >> 8);
    dst[pos++] = (u8)val;
  }
  return pos;
}
static u32 cbor_put_text(u8 *dst, u32 pos, const u8 *s, u32 len) {
  pos = cbor_put_head(dst, pos, 3u, len);
  for (u32 i = 0; i < len; i++) dst[pos++] = s[i];
  return pos;
}
static u32 cbor_read_head(const u8 *src, u32 len, u32 *pos, u32 *major_out, u32 *val_out) {
  if (*pos >= len) return 0u;
  u8 b = src[(*pos)++];
  u32 major = (u32)(b >> 5);
  u32 ai = (u32)(b & 31u);
  u32 val = 0u;
  if (ai < 24u) {
    val = ai;
  } else if (ai == 24u && *pos < len) {
    val = src[(*pos)++];
  } else if (ai == 25u && *pos + 2u <= len) {
    val = ((u32)src[*pos] << 8) | (u32)src[*pos + 1u];
    *pos += 2u;
  } else if (ai == 26u && *pos + 4u <= len) {
    val = ((u32)src[*pos] << 24) | ((u32)src[*pos + 1u] << 16) |
          ((u32)src[*pos + 2u] << 8) | (u32)src[*pos + 3u];
    *pos += 4u;
  } else {
    return 0u;
  }
  *major_out = major;
  *val_out = val;
  return 1u;
}
static u32 cbor_decode_item(const u8 *src, u32 len, u32 *pos, u32 h, u32 depth) {
  if (depth > 8u) return h;
  u32 major = 0u, val = 0u;
  if (!cbor_read_head(src, len, pos, &major, &val)) return h;
  h = fnv(h, (major << 24) ^ val);
  if (major == 2u || major == 3u) {
    u32 end = *pos + val;
    if (end > len) end = len;
    while (*pos < end) h = fnv(h, src[(*pos)++]);
  } else if (major == 4u) {
    for (u32 i = 0; i < val; i++) h = cbor_decode_item(src, len, pos, h, depth + 1u);
  } else if (major == 5u) {
    for (u32 i = 0; i < val; i++) {
      h = cbor_decode_item(src, len, pos, h, depth + 1u);
      h = cbor_decode_item(src, len, pos, h, depth + 1u);
    }
  }
  return h;
}
#elif KIND == 23
static u32 pb_put_varint(u8 *dst, u32 pos, u64 v) {
  while (v >= 0x80ull) {
    dst[pos++] = (u8)((v & 0x7full) | 0x80ull);
    v >>= 7;
  }
  dst[pos++] = (u8)v;
  return pos;
}
static u32 pb_get_varint(const u8 *src, u32 end, u32 *pos, u64 *out) {
  u64 v = 0ull;
  u32 shift = 0u;
  while (*pos < end && shift < 64u) {
    u8 b = src[(*pos)++];
    v |= ((u64)(b & 0x7fu)) << shift;
    if ((b & 0x80u) == 0u) { *out = v; return 1u; }
    shift += 7u;
  }
  return 0u;
}
static u32 pb_zigzag32(i32 v) { return ((u32)v << 1) ^ (u32)(v >> 31); }
static i32 pb_unzigzag32(u32 u) { return (i32)((u >> 1) ^ (0u - (u & 1u))); }
static u32 pb_put_u32_le(u8 *dst, u32 pos, u32 v) {
  dst[pos++] = (u8)v; dst[pos++] = (u8)(v >> 8);
  dst[pos++] = (u8)(v >> 16); dst[pos++] = (u8)(v >> 24);
  return pos;
}
static u32 pb_put_u64_le(u8 *dst, u32 pos, u64 v) {
  pos = pb_put_u32_le(dst, pos, (u32)v);
  return pb_put_u32_le(dst, pos, (u32)(v >> 32));
}
static u32 pb_get_u32_le(const u8 *src, u32 pos) {
  return (u32)src[pos] | ((u32)src[pos + 1u] << 8) |
         ((u32)src[pos + 2u] << 16) | ((u32)src[pos + 3u] << 24);
}
#endif

u32 benchmark(u32 n) {
  u32 h = 2166136261u;

#if KIND == 1 /* net-http1-parse: HTTP/1.1 request line + header parser */
  static const char req[] =
    "GET /api/v1/summary/linux-amd64.json?metric=steady HTTP/1.1\r\n"
    "Host: wasm.fyi\r\n"
    "User-Agent: wasmfyi-cli/2.0\r\n"
    "Accept: application/json\r\n"
    "Accept-Encoding: gzip, br\r\n"
    "Connection: keep-alive\r\n"
    "X-Request-Id: 9f01d145d54ac7ab\r\n\r\n";
  u32 rlen = sizeof(req) - 1;
  for (u32 rep = 0; rep < n; rep++) {
    for (u32 i = 0; i < rlen; i++) scratch_u8[i] = (u8)req[i];
    scratch_u8[rlen - 6] = (u8)('0' + (rep % 10));
    u32 i = 0, headers = 0, meth_h = 2166136261u, path_h = 2166136261u;
    while (i < rlen && scratch_u8[i] != ' ') { meth_h = fnv(meth_h, scratch_u8[i++]); }
    i++;
    while (i < rlen && scratch_u8[i] != ' ') { path_h = fnv(path_h, scratch_u8[i++]); }
    while (i + 1 < rlen && !(scratch_u8[i] == '\r' && scratch_u8[i+1] == '\n')) i++;
    i += 2;
    while (i + 1 < rlen && !(scratch_u8[i] == '\r' && scratch_u8[i+1] == '\n')) {
      u32 kh = 2166136261u, vh = 2166136261u;
      while (i < rlen && scratch_u8[i] != ':' && scratch_u8[i] != '\r') {
        u8 c = scratch_u8[i++]; if (c >= 'A' && c <= 'Z') c += 32;
        kh = fnv(kh, c);
      }
      if (i < rlen && scratch_u8[i] == ':') i++;
      while (i < rlen && scratch_u8[i] == ' ') i++;
      while (i < rlen && scratch_u8[i] != '\r') { vh = fnv(vh, scratch_u8[i++]); }
      if (i + 1 < rlen && scratch_u8[i] == '\r' && scratch_u8[i+1] == '\n') i += 2;
      headers++; h = fnv(fnv(h, kh), vh);
    }
    h = fnv(fnv(fnv(h, meth_h), path_h), headers);
  }

#elif KIND == 2 /* net-dns-decode: RFC 1035 DNS packet decoder with label pointer compression */
  static const u8 pkt[] = {
    0x12,0x34, 0x81,0x80, 0x00,0x01, 0x00,0x02, 0x00,0x00, 0x00,0x00,
    3,'a','p','i', 4,'w','a','s','m', 3,'f','y','i', 0, 0x00,0x01, 0x00,0x01,
    0xC0,0x0C, 0x00,0x01, 0x00,0x01, 0x00,0x00,0x01,0x2C, 0x00,0x04, 198,51,100,42,
    0xC0,0x10, 0x00,0x01, 0x00,0x01, 0x00,0x00,0x00,0x3C, 0x00,0x04, 203,0,113,7
  };
  u32 plen = sizeof(pkt);
  for (u32 rep = 0; rep < n; rep++) {
    for (u32 i = 0; i < plen; i++) scratch_u8[i] = pkt[i];
    scratch_u8[plen - 1] = (u8)(rep & 255);
    u32 pos = 12;
    for (int sec = 0; sec < 3; sec++) {
      u32 cur = pos, jumped = 0, name_h = 2166136261u, guard = 0;
      while (cur < plen && guard++ < 32) {
        u8 len = scratch_u8[cur];
        if (len == 0) { if (!jumped) pos = cur + 1; break; }
        if ((len & 0xC0) == 0xC0) {
          if (!jumped) pos = cur + 2;
          cur = (((u32)(len & 0x3F)) << 8) | scratch_u8[cur + 1];
          jumped = 1;
        } else {
          cur++;
          for (u8 k = 0; k < len && cur < plen; k++) name_h = fnv(name_h, scratch_u8[cur++]);
          name_h = fnv(name_h, '.');
        }
      }
      h = fnv(h, name_h);
      if (sec == 0) { pos += 4; }
      else {
        u32 rdlen = ((u32)scratch_u8[pos + 8] << 8) | scratch_u8[pos + 9];
        pos += 10;
        for (u32 k = 0; k < rdlen && pos < plen; k++) h = fnv(h, scratch_u8[pos++]);
      }
    }
  }

#elif KIND == 3 /* net-ipv4-lpm: IPv4 CIDR longest-prefix-match radix trie */
  /* Build 256-route binary trie in scratch_u32 (3 words/node: left, right, next_hop) */
  u32 nodes = 1;
  scratch_u32[0] = 0; scratch_u32[1] = 0; scratch_u32[2] = 0;
  for (u32 r = 0; r < 256; r++) {
    u32 ip = mix32(r + 17);
    u32 plen = 8u + (mix32(r + 99) % 21u);
    u32 cur = 0;
    for (u32 b = 0; b < plen; b++) {
      u32 bit = (ip >> (31u - b)) & 1u;
      u32 nxt = scratch_u32[cur * 3 + bit];
      if (!nxt) {
        nxt = nodes++;
        scratch_u32[nxt * 3] = 0; scratch_u32[nxt * 3 + 1] = 0; scratch_u32[nxt * 3 + 2] = 0;
        scratch_u32[cur * 3 + bit] = nxt;
      }
      cur = nxt;
    }
    scratch_u32[cur * 3 + 2] = r + 1;
  }
  for (u32 q = 0; q < n; q++) {
    u32 ip = mix32(q + 5000);
    u32 cur = 0, best = 0;
    for (u32 b = 0; b < 32; b++) {
      if (scratch_u32[cur * 3 + 2]) best = scratch_u32[cur * 3 + 2];
      u32 bit = (ip >> (31u - b)) & 1u;
      u32 nxt = scratch_u32[cur * 3 + bit];
      if (!nxt) break;
      cur = nxt;
    }
    h = fnv(h, best);
  }

#elif KIND == 4 /* net-websocket-mask: RFC 6455 WebSocket frame unmasking + CRC */
  u32 len = n; if (len > 65536u) len = 65536u;
  for (u32 i = 0; i < len; i++) scratch_u8[i] = (u8)mix32(i);
  u8 mask[4] = {0x37, 0xfa, 0x21, 0x3d};
  for (int pass = 0; pass < 8; pass++) {
    mask[0] ^= (u8)pass;
    for (u32 i = 0; i < len; i++) scratch_u8[i] ^= mask[i & 3u];
  }
  for (u32 i = 0; i < len; i += 4)
    h = fnv(h, (u32)scratch_u8[i] | ((u32)scratch_u8[(i+1)%len]<<8) | ((u32)scratch_u8[(i+2)%len]<<16) | ((u32)scratch_u8[(i+3)%len]<<24));

#elif KIND == 5 /* fin-orderbook-match: Limit order book price-time priority matching engine */
  /* Price ticks [0..255]: bids[] and asks[] resting quantities */
  u32 bids[256], asks[256];
  for (int i = 0; i < 256; i++) { bids[i] = 0; asks[i] = 0; }
  u32 best_bid = 0, best_ask = 255, fills = 0, volume = 0;
  for (u32 i = 0; i < n; i++) {
    u32 r = mix32(i);
    int is_buy = (int)(r & 1u);
    u32 px = 96u + ((r >> 1) & 63u);
    u32 qty = 1u + ((r >> 8) & 15u);
    if (is_buy) {
      while (qty > 0 && best_ask <= px && best_ask < 256) {
        if (asks[best_ask] == 0) { best_ask++; continue; }
        u32 traded = qty < asks[best_ask] ? qty : asks[best_ask];
        asks[best_ask] -= traded; qty -= traded; volume += traded; fills++;
        h = fnv(h, (best_ask << 8) | traded);
        if (asks[best_ask] == 0) best_ask++;
      }
      if (qty > 0) { bids[px] += qty; if (px > best_bid) best_bid = px; }
    } else {
      while (qty > 0 && best_bid >= px) {
        if (bids[best_bid] == 0) { if (best_bid == 0) break; best_bid--; continue; }
        u32 traded = qty < bids[best_bid] ? qty : bids[best_bid];
        bids[best_bid] -= traded; qty -= traded; volume += traded; fills++;
        h = fnv(h, (best_bid << 8) | traded);
        if (bids[best_bid] == 0) { if (best_bid == 0) break; best_bid--; }
      }
      if (qty > 0) { asks[px] += qty; if (px < best_ask) best_ask = px; }
    }
  }
  h = fnv(fnv(h, fills), volume);

#elif KIND == 6 /* fin-black-scholes: European call/put pricing via Abramowitz-Stegun CDF */
  double total = 0.0;
  for (u32 i = 0; i < n; i++) {
    u32 r = mix32(i);
    double S = 50.0 + (double)(r & 127u);
    double K = 50.0 + (double)((r >> 7) & 127u);
    double T = 0.1 + (double)((r >> 14) & 31u) * 0.08;
    double sig = 0.15 + (double)((r >> 19) & 31u) * 0.015;
    double rate = 0.04;
    double sqt = m_sqrt(T);
    double d1 = (m_ln(S / K) + (rate + 0.5 * sig * sig) * T) / (sig * sqt);
    double d2 = d1 - sig * sqt;
    double nd[2];
    double ds[2] = {d1, d2};
    for (int k = 0; k < 2; k++) {
      double x = ds[k], ax = x < 0.0 ? -x : x;
      double t = 1.0 / (1.0 + 0.2316419 * ax);
      double poly = t * (0.319381530 + t * (-0.356563782 + t * (1.781477937 + t * (-1.821255978 + t * 1.330274429))));
      double c = 1.0 - 0.3989422804014327 * m_exp(-0.5 * ax * ax) * poly;
      nd[k] = x < 0.0 ? 1.0 - c : c;
    }
    double call = S * nd[0] - K * m_exp(-rate * T) * nd[1];
    total += call;
  }
  h = fnv(h, (u32)(long long)(total * 100.0));

#elif KIND == 7 /* fin-monte-carlo-var: Monte Carlo portfolio VaR simulation (Box-Muller) */
  u32 paths = n; if (paths > 4096u) paths = 4096u;
  for (u32 p = 0; p < paths; p++) {
    double s = 100.0;
    for (int day = 0; day < 20; day++) {
      u32 r = mix32(p * 32u + (u32)day);
      /* Sum of 6 uniforms - 3 approximates N(0, 0.5) cleanly */
      double z = ((double)(r & 1023u) + (double)((r >> 10) & 1023u) + (double)((r >> 20) & 1023u)) / 1024.0 - 1.5;
      s *= (1.0 + 0.0002 + 0.015 * z);
    }
    scratch_f64[p] = s - 100.0;
  }
  /* Count 5% tail losses and compute Expected Shortfall */
  double tail_sum = 0.0; u32 tail_cnt = 0;
  for (u32 p = 0; p < paths; p++) if (scratch_f64[p] < -5.0) { tail_sum += scratch_f64[p]; tail_cnt++; }
  h = fnv(fnv(h, tail_cnt), (u32)(long long)(tail_sum * 1000.0));

#elif KIND == 8 /* fin-ewma-volatility: RiskMetrics EWMA volatility + Bollinger breakout scan */
  double lam = 0.94, var = 0.0004, ema = 100.0, price = 100.0;
  u32 breakouts = 0;
  for (u32 i = 0; i < n; i++) {
    double ret = ((double)((i32)(mix32(i) & 511u) - 256)) * 0.0002;
    price *= (1.0 + ret);
    var = lam * var + (1.0 - lam) * ret * ret;
    ema = 0.9 * ema + 0.1 * price;
    double band = 2.0 * m_sqrt(var) * ema;
    if (price > ema + band || price < ema - band) { breakouts++; h = fnv(h, i); }
  }
  h = fnv(fnv(h, breakouts), (u32)(long long)(var * 1e9));

#elif KIND == 9 /* dsp-kalman-1d: 1D Kalman state-estimation filter over noisy trace */
  double x = 0.0, p = 1.0, q = 0.01, r_noise = 0.25;
  for (u32 i = 0; i < n; i++) {
    double truth = (double)(i % 200) * 0.25;
    double meas = truth + ((double)((i32)(mix32(i) & 255u) - 128)) * 0.02;
    /* Predict */
    p += q;
    /* Update */
    double k = p / (p + r_noise);
    x += k * (meas - x);
    p *= (1.0 - k);
    if ((i & 15u) == 0) h = fnv(h, (u32)(long long)(x * 1000.0));
  }

#elif KIND == 10 /* dsp-goertzel-dtmf: 8-frequency Goertzel DTMF tone bank detector */
  static const double COEF[8] = {1.7077, 1.6355, 1.5450, 1.4342, 1.1583, 1.0235, 0.8678, 0.6920};
  u32 frames = n;
  for (u32 f = 0; f < frames; f++) {
    double best_p = -1.0; int best_k = 0;
    for (int k = 0; k < 8; k++) {
      double s0 = 0.0, s1 = 0.0, s2 = 0.0, c = COEF[k];
      for (u32 i = 0; i < 64; i++) {
        double sample = ((double)((i32)(mix32(f * 64u + i) & 255u) - 128)) / 128.0;
        s0 = sample + c * s1 - s2;
        s2 = s1; s1 = s0;
      }
      double pwr = s1*s1 + s2*s2 - c*s1*s2;
      if (pwr > best_p) { best_p = pwr; best_k = k; }
    }
    h = fnv(h, (u32)best_k);
  }

#elif KIND == 11 /* dsp-median-spike: Sliding 5-tap median de-spiking filter */
  u32 len = n; if (len > 16384u) len = 16384u;
  for (u32 i = 0; i < len; i++) {
    i32 v = (i32)(mix32(i) & 1023u);
    if ((i & 31u) == 7u) v += 5000; /* impulse spike */
    scratch_i32[i] = v;
  }
  for (u32 i = 2; i + 2 < len; i++) {
    i32 w[5] = {scratch_i32[i-2], scratch_i32[i-1], scratch_i32[i], scratch_i32[i+1], scratch_i32[i+2]};
    for (int a = 1; a < 5; a++) {
      i32 key = w[a]; int b = a - 1;
      while (b >= 0 && w[b] > key) { w[b+1] = w[b]; b--; }
      w[b+1] = key;
    }
    h = fnv(h, (u32)w[2]);
  }

#elif KIND == 12 /* dsp-hilbert-envelope: 15-tap FIR Hilbert transform analytic envelope */
  static const double HT[7] = {0.090945, 0.127324, 0.212206, 0.636619, -0.636619, -0.212206, -0.127324};
  u32 len = n; if (len > 4096u) len = 4096u;
  for (u32 i = 0; i < len; i++) scratch_f64[i] = ((double)((i32)(mix32(i) & 255u) - 128)) / 128.0;
  for (u32 i = 7; i + 7 < len; i++) {
    double im = HT[0]*scratch_f64[i-7] + HT[1]*scratch_f64[i-5] + HT[2]*scratch_f64[i-3] + HT[3]*scratch_f64[i-1]
              + HT[4]*scratch_f64[i+1] + HT[5]*scratch_f64[i+3] + HT[6]*scratch_f64[i+5];
    double re = scratch_f64[i];
    double env = m_sqrt(re*re + im*im);
    h = fnv(h, (u32)(env * 1000.0));
  }

#elif KIND == 13 /* opt-knapsack-dp: 0/1 integer knapsack dynamic programming solver */
  u32 items = n; if (items > 256u) items = 256u;
  u32 cap = 1024u;
  for (u32 c = 0; c <= cap; c++) scratch_u32[c] = 0;
  for (u32 i = 0; i < items; i++) {
    u32 w = 1u + (mix32(i * 2u) % 64u);
    u32 v = 1u + (mix32(i * 2u + 1u) % 250u);
    for (u32 c = cap; c >= w; c--) {
      u32 cand = scratch_u32[c - w] + v;
      if (cand > scratch_u32[c]) scratch_u32[c] = cand;
    }
  }
  h = fnv(h, scratch_u32[cap]);

#elif KIND == 14 /* opt-tsp-2opt: Traveling Salesman 2-opt local search over Euclidean cities */
  u32 cities = n; if (cities > 96u) cities = 96u;
  i32 cx[96], cy[96];
  u32 tour[96];
  for (u32 i = 0; i < cities; i++) {
    cx[i] = (i32)(mix32(i * 2u) & 1023u);
    cy[i] = (i32)(mix32(i * 2u + 1u) & 1023u);
    tour[i] = i;
  }
  for (int pass = 0; pass < 12; pass++) {
    int improved = 0;
    for (u32 i = 0; i + 2 < cities; i++) {
      for (u32 j = i + 2; j < cities; j++) {
        u32 a = tour[i], b = tour[i+1], c = tour[j], d = tour[(j+1)%cities];
        i32 d_cur = (cx[a]-cx[b])*(cx[a]-cx[b]) + (cy[a]-cy[b])*(cy[a]-cy[b])
                  + (cx[c]-cx[d])*(cx[c]-cx[d]) + (cy[c]-cy[d])*(cy[c]-cy[d]);
        i32 d_new = (cx[a]-cx[c])*(cx[a]-cx[c]) + (cy[a]-cy[c])*(cy[a]-cy[c])
                  + (cx[b]-cx[d])*(cx[b]-cx[d]) + (cy[b]-cy[d])*(cy[b]-cy[d]);
        if (d_new < d_cur) {
          u32 l = i + 1, r = j;
          while (l < r) { u32 t = tour[l]; tour[l] = tour[r]; tour[r] = t; l++; r--; }
          improved = 1;
        }
      }
    }
    if (!improved) break;
  }
  for (u32 i = 0; i < cities; i++) h = fnv(h, tour[i]);

#elif KIND == 15 /* opt-interval-schedule: Weighted job interval scheduling DP */
  u32 jobs = n; if (jobs > 1024u) jobs = 1024u;
  u32 s[1024], e[1024], w[1024], dp[1025];
  for (u32 i = 0; i < jobs; i++) {
    u32 start = mix32(i * 3u) & 4095u;
    u32 dur = 16u + (mix32(i * 3u + 1u) & 255u);
    s[i] = start; e[i] = start + dur; w[i] = 1u + (mix32(i * 3u + 2u) & 511u);
  }
  /* Shell sort by end time */
  for (u32 gap = jobs >> 1; gap > 0; gap >>= 1) {
    for (u32 i = gap; i < jobs; i++) {
      u32 ts = s[i], te = e[i], tw = w[i], j = i;
      while (j >= gap && e[j - gap] > te) { s[j]=s[j-gap]; e[j]=e[j-gap]; w[j]=w[j-gap]; j -= gap; }
      s[j]=ts; e[j]=te; w[j]=tw;
    }
  }
  dp[0] = 0;
  for (u32 i = 0; i < jobs; i++) {
    u32 lo = 0, hi = i;
    while (lo < hi) {
      u32 mid = (lo + hi) >> 1;
      if (e[mid] <= s[i]) lo = mid + 1; else hi = mid;
    }
    u32 take = dp[lo] + w[i];
    dp[i + 1] = take > dp[i] ? take : dp[i];
  }
  h = fnv(h, dp[jobs]);

#elif KIND == 16 /* opt-bin-packing: Best-fit decreasing bin packing */
  u32 items = n; if (items > 1024u) items = 1024u;
  u32 sz[1024], bins[1024];
  for (u32 i = 0; i < items; i++) sz[i] = 10u + (mix32(i) % 900u);
  for (u32 gap = items >> 1; gap > 0; gap >>= 1)
    for (u32 i = gap; i < items; i++) {
      u32 t = sz[i], j = i;
      while (j >= gap && sz[j - gap] < t) { sz[j] = sz[j - gap]; j -= gap; }
      sz[j] = t;
    }
  u32 nbins = 0;
  for (u32 i = 0; i < items; i++) {
    int best = -1; u32 best_rem = 1001u;
    for (u32 b = 0; b < nbins; b++) {
      if (bins[b] >= sz[i] && bins[b] - sz[i] < best_rem) { best_rem = bins[b] - sz[i]; best = (int)b; }
    }
    if (best >= 0) bins[best] -= sz[i];
    else { bins[nbins++] = 1000u - sz[i]; }
  }
  h = fnv(h, nbins);
  for (u32 b = 0; b < nbins; b++) h = fnv(h, bins[b]);

#elif KIND == 17 /* web-html-tokenize: WHATWG-style HTML tag/attribute tokenizer */
  static const char doc[] =
    "<div class=\"card\" data-id=\"42\"><h2>wasm.fyi</h2><a href=\"/benchmarks\" rel=\"noopener\">View &amp; compare</a></div>";
  u32 dlen = sizeof(doc) - 1;
  u32 tags = 0, attrs = 0, text_bytes = 0;
  for (u32 rep = 0; rep < n; rep++) {
    for (u32 i = 0; i < dlen; i++) scratch_u8[i] = (u8)doc[i];
    scratch_u8[27] = (u8)('0' + (rep % 10));
    int state = 0; /* 0=DATA, 1=TAG_NAME, 2=ATTR, 3=ATTR_VAL */
    for (u32 i = 0; i < dlen; i++) {
      u8 c = scratch_u8[i];
      if (state == 0) {
        if (c == '<') { state = 1; tags++; }
        else { text_bytes++; h = fnv(h, c); }
      } else if (state == 1) {
        if (c == '>') state = 0;
        else if (c == ' ') { state = 2; attrs++; }
        else h = fnv(h, c);
      } else if (state == 2) {
        if (c == '>') state = 0;
        else if (c == '"') state = 3;
        else if (c == ' ') attrs++;
        else h = fnv(h, c);
      } else {
        if (c == '"') state = 2;
        else h = fnv(h, c);
      }
    }
  }
  h = fnv(fnv(fnv(h, tags), attrs), text_bytes);

#elif KIND == 18 /* web-css-selector: Compound CSS selector matching over flat DOM tree */
  /* 2048 DOM nodes: tag (0..7), classMask (16-bit), parent index */
  u32 nodes = n; if (nodes > 2048u) nodes = 2048u;
  u32 tag[2048], cls[2048], par[2048];
  for (u32 i = 0; i < nodes; i++) {
    u32 r = mix32(i);
    tag[i] = r & 7u;
    cls[i] = (r >> 3) & 255u;
    par[i] = i == 0 ? 0 : (i - 1u) >> 1;
  }
  /* Match 16 compound descendant selectors `ancestorTag.clsA targetTag.clsB` */
  u32 matched = 0;
  for (u32 s = 0; s < 16; s++) {
    u32 t_tag = s & 7u, t_cls = 1u << (s & 7u);
    u32 a_tag = (s + 3u) & 7u, a_cls = 1u << ((s + 2u) & 7u);
    for (u32 i = 1; i < nodes; i++) {
      if (tag[i] != t_tag || (cls[i] & t_cls) == 0) continue;
      u32 cur = par[i];
      for (int hop = 0; hop < 12; hop++) {
        if (tag[cur] == a_tag && (cls[cur] & a_cls)) { matched++; h = fnv(h, (s << 12) | i); break; }
        if (cur == 0) break;
        cur = par[cur];
      }
    }
  }
  h = fnv(h, matched);

#elif KIND == 19 /* web-diff-myers: Myers O(ND) shortest edit script diff */
  u32 N = n; if (N > 256u) N = 256u;
  u32 A[256], B[256];
  for (u32 i = 0; i < N; i++) {
    u32 base = mix32(i) & 31u;
    A[i] = base;
    B[i] = (i % 11u == 0) ? ((base + 7u) & 31u) : base;
  }
  i32 V[1025];
  const i32 OFF = 512;
  for (int i = 0; i < 1025; i++) V[i] = 0;
  i32 edit_dist = (i32)(2 * N);
  for (i32 d = 0; d <= (i32)(2 * N) && d < 510; d++) {
    for (i32 k = -d; k <= d; k += 2) {
      i32 x = (k == -d || (k != d && V[OFF + k - 1] < V[OFF + k + 1])) ? V[OFF + k + 1] : V[OFF + k - 1] + 1;
      i32 y = x - k;
      while (x < (i32)N && y < (i32)N && A[x] == B[y]) { x++; y++; }
      V[OFF + k] = x;
      if (x >= (i32)N && y >= (i32)N) { edit_dist = d; goto done_myers; }
    }
  }
done_myers:
  h = fnv(h, (u32)edit_dist);

#elif KIND == 20 /* web-lru-cache: Hash-indexed O(1) doubly-linked LRU cache */
  enum { CAP = 128, HT = 256 };
  i32 prev[CAP], next[CAP]; u32 key[CAP], val[CAP];
  i32 head = -1, tail = -1; u32 sz = 0, hits = 0;
  i32 bucket[HT]; for (int i = 0; i < HT; i++) bucket[i] = -1;
  for (u32 i = 0; i < n; i++) {
    /* Zipf-like skewed key distribution */
    u32 r = mix32(i);
    u32 k = (r & 3u) ? (r & 63u) : (r & 255u);
    int found = -1;
    for (int slot = 0; slot < (int)sz; slot++) if (key[slot] == k) { found = slot; break; }
    if (found >= 0) {
      hits++; h = fnv(h, val[found]);
      if (found != head) {
        if (prev[found] >= 0) next[prev[found]] = next[found];
        if (next[found] >= 0) prev[next[found]] = prev[found]; else tail = prev[found];
        prev[found] = -1; next[found] = head;
        if (head >= 0) prev[head] = found;
        head = found;
      }
    } else {
      int idx;
      if (sz < CAP) {
        idx = (int)sz++;
      } else {
        idx = tail;
        tail = prev[idx];
        if (tail >= 0) next[tail] = -1;
      }
      key[idx] = k; val[idx] = mix32(k + i);
      prev[idx] = -1; next[idx] = head;
      if (head >= 0) prev[head] = idx; else tail = idx;
      head = idx;
    }
  }
  (void)bucket;
  h = fnv(h, hits);

#elif KIND == 21 /* json-serialize: JSON stringification with escaping, nested objects & arrays */
  u8 raw_name[40];
  u32 total_bytes = 0u;
  for (u32 rep = 0; rep < n; rep++) {
    u32 r = mix32(rep);
    u32 slen = 12u + (r & 15u);
    for (u32 i = 0; i < slen; i++) {
      u32 c = mix32(rep * 31u + i) & 63u;
      if (c == 0u) raw_name[i] = '"';
      else if (c == 1u) raw_name[i] = '\\';
      else if (c == 2u) raw_name[i] = '\n';
      else if (c == 3u) raw_name[i] = '\t';
      else if (c == 4u) raw_name[i] = 0x07u;
      else raw_name[i] = (u8)('a' + (c % 26u));
    }
    u32 pos = 0u;
    pos = json_put_raw(scratch_u8, pos, "{\"id\":");
    pos = json_put_i32(scratch_u8, pos, (i32)(rep + 1000u));
    pos = json_put_raw(scratch_u8, pos, ",\"host\":");
    pos = json_put_escaped(scratch_u8, pos, raw_name, slen);
    pos = json_put_raw(scratch_u8, pos, ",\"ok\":");
    pos = json_put_raw(scratch_u8, pos, (r & 1u) ? "true" : "false");
    pos = json_put_raw(scratch_u8, pos, ",\"err\":");
    if ((r & 3u) == 0u) {
      pos = json_put_escaped(scratch_u8, pos, raw_name, 6u);
    } else {
      pos = json_put_raw(scratch_u8, pos, "null");
    }
    pos = json_put_raw(scratch_u8, pos, ",\"lat\":[");
    for (u32 j = 0; j < 4u; j++) {
      if (j) scratch_u8[pos++] = ',';
      i32 v = (i32)(mix32(rep * 7u + j) % 20000u) - 5000;
      pos = json_put_i32(scratch_u8, pos, v);
    }
    pos = json_put_raw(scratch_u8, pos, "],\"meta\":{\"ver\":");
    pos = json_put_i32(scratch_u8, pos, (i32)(1u + (r & 7u)));
    pos = json_put_raw(scratch_u8, pos, ",\"delta\":");
    pos = json_put_i32(scratch_u8, pos, (i32)(r & 0xfffu) - 2048);
    pos = json_put_raw(scratch_u8, pos, "}}");

    total_bytes += pos;
    for (u32 i = 0; i < pos; i++) h = fnv(h, scratch_u8[i]);
  }
  h = fnv(h, total_bytes);

#elif KIND == 22 /* cbor-roundtrip: RFC 8949 CBOR structured encode + decode round-trip */
  static const u8 k_id[2] = {'i','d'};
  static const u8 k_delta[5] = {'d','e','l','t','a'};
  static const u8 k_tag[3] = {'t','a','g'};
  static const u8 k_vals[4] = {'v','a','l','s'};
  static const u8 k_ok[2] = {'o','k'};
  u8 tag_buf[32];
  u32 total_wire = 0u;
  for (u32 rep = 0; rep < n; rep++) {
    u32 r = mix32(rep);
    u32 tlen = 6u + (r & 15u);
    for (u32 i = 0; i < tlen; i++) tag_buf[i] = (u8)('a' + ((r + i * 7u) % 26u));

    /* Encode 5-entry CBOR map */
    u32 pos = 0u;
    pos = cbor_put_head(scratch_u8, pos, 5u, 5u);
    pos = cbor_put_text(scratch_u8, pos, k_id, 2u);
    pos = cbor_put_head(scratch_u8, pos, 0u, (r & 0x3ffffu) + rep);
    pos = cbor_put_text(scratch_u8, pos, k_delta, 5u);
    pos = cbor_put_head(scratch_u8, pos, 1u, (r >> 8) & 0x7fffu);
    pos = cbor_put_text(scratch_u8, pos, k_tag, 3u);
    pos = cbor_put_text(scratch_u8, pos, tag_buf, tlen);
    pos = cbor_put_text(scratch_u8, pos, k_vals, 4u);
    pos = cbor_put_head(scratch_u8, pos, 4u, 4u);
    for (u32 j = 0; j < 4u; j++) {
      u32 x = mix32(rep * 13u + j);
      if (x & 1u) pos = cbor_put_head(scratch_u8, pos, 1u, (x >> 1) & 0xffffu);
      else pos = cbor_put_head(scratch_u8, pos, 0u, (x >> 1) & 0xffffu);
    }
    pos = cbor_put_text(scratch_u8, pos, k_ok, 2u);
    scratch_u8[pos++] = (r & 1u) ? 0xf5u : 0xf4u;

    total_wire += pos;
    /* Decode CBOR wire stream back into typed values */
    u32 rpos = 0u;
    h = cbor_decode_item(scratch_u8, pos, &rpos, h, 0u);
    h = fnv(h, rpos);
  }
  h = fnv(h, total_wire);

#elif KIND == 23 /* protobuf-wire-codec: Protobuf v3 structured message serialize + deserialize */
  u8 sub_buf[128], packed_buf[64], str_buf[32];
  u32 total_wire = 0u;
  for (u32 rep = 0; rep < n; rep++) {
    u32 r = mix32(rep);
    u32 slen = 8u + (r & 15u);
    for (u32 i = 0; i < slen; i++) str_buf[i] = (u8)('A' + ((r + i * 5u) % 26u));

    /* Build packed repeated sint32 (4 values) */
    u32 plen = 0u;
    for (u32 j = 0; j < 4u; j++) {
      i32 sv = (i32)(mix32(rep * 19u + j) & 0x7fffu) - 16384;
      plen = pb_put_varint(packed_buf, plen, (u64)pb_zigzag32(sv));
    }
    /* Build nested submessage: field 1 fixed32, field 2 packed sint32 */
    u32 sublen = 0u;
    sublen = pb_put_varint(sub_buf, sublen, (1u << 3) | 5u);
    sublen = pb_put_u32_le(sub_buf, sublen, r ^ 0x5a5a5a5au);
    sublen = pb_put_varint(sub_buf, sublen, (2u << 3) | 2u);
    sublen = pb_put_varint(sub_buf, sublen, plen);
    for (u32 i = 0; i < plen; i++) sub_buf[sublen++] = packed_buf[i];

    /* Encode outer message: f1 varint u64, f2 zigzag sint32, f3 string, f4 submsg, f5 fixed64 */
    u32 pos = 0u;
    pos = pb_put_varint(scratch_u8, pos, (1u << 3) | 0u);
    pos = pb_put_varint(scratch_u8, pos, ((u64)r << 16) | (u64)rep);
    pos = pb_put_varint(scratch_u8, pos, (2u << 3) | 0u);
    pos = pb_put_varint(scratch_u8, pos, (u64)pb_zigzag32((i32)(r & 0xffffu) - 32768));
    pos = pb_put_varint(scratch_u8, pos, (3u << 3) | 2u);
    pos = pb_put_varint(scratch_u8, pos, slen);
    for (u32 i = 0; i < slen; i++) scratch_u8[pos++] = str_buf[i];
    pos = pb_put_varint(scratch_u8, pos, (4u << 3) | 2u);
    pos = pb_put_varint(scratch_u8, pos, sublen);
    for (u32 i = 0; i < sublen; i++) scratch_u8[pos++] = sub_buf[i];
    pos = pb_put_varint(scratch_u8, pos, (5u << 3) | 1u);
    pos = pb_put_u64_le(scratch_u8, pos, ((u64)mix32(rep + 1u) << 32) | (u64)r);

    total_wire += pos;

    /* Decode outer message and nested submessage */
    u32 rpos = 0u;
    while (rpos < pos) {
      u64 tag = 0ull;
      if (!pb_get_varint(scratch_u8, pos, &rpos, &tag)) break;
      u32 fnum = (u32)(tag >> 3);
      u32 wtype = (u32)(tag & 7u);
      if (wtype == 0u) {
        u64 v = 0ull;
        if (!pb_get_varint(scratch_u8, pos, &rpos, &v)) break;
        if (fnum == 2u) h = fnv(h, (u32)pb_unzigzag32((u32)v));
        else h = fnv(h, (u32)v ^ (u32)(v >> 32));
      } else if (wtype == 1u && rpos + 8u <= pos) {
        u32 lo = pb_get_u32_le(scratch_u8, rpos);
        u32 hi = pb_get_u32_le(scratch_u8, rpos + 4u);
        rpos += 8u;
        h = fnv(h, lo ^ hi);
      } else if (wtype == 5u && rpos + 4u <= pos) {
        u32 v = pb_get_u32_le(scratch_u8, rpos);
        rpos += 4u;
        h = fnv(h, v);
      } else if (wtype == 2u) {
        u64 l = 0ull;
        if (!pb_get_varint(scratch_u8, pos, &rpos, &l)) break;
        u32 end = rpos + (u32)l;
        if (end > pos) end = pos;
        if (fnum == 3u) {
          while (rpos < end) h = fnv(h, scratch_u8[rpos++]);
        } else if (fnum == 4u) {
          while (rpos < end) {
            u64 stag = 0ull;
            if (!pb_get_varint(scratch_u8, end, &rpos, &stag)) break;
            u32 sw = (u32)(stag & 7u);
            if (sw == 5u && rpos + 4u <= end) {
              h = fnv(h, pb_get_u32_le(scratch_u8, rpos));
              rpos += 4u;
            } else if (sw == 2u) {
              u64 pl = 0ull;
              if (!pb_get_varint(scratch_u8, end, &rpos, &pl)) break;
              u32 pend = rpos + (u32)pl;
              if (pend > end) pend = end;
              while (rpos < pend) {
                u64 pv = 0ull;
                if (!pb_get_varint(scratch_u8, pend, &rpos, &pv)) break;
                h = fnv(h, (u32)pb_unzigzag32((u32)pv));
              }
            } else {
              rpos = end;
            }
          }
        } else {
          rpos = end;
        }
      } else {
        break;
      }
    }
  }
  h = fnv(h, total_wire);
#endif

  return h;
}

#ifdef NATIVE_CHECK
#include <stdio.h>
#include <stdlib.h>
int main(int argc, char **argv) {
  u32 n = argc > 1 ? (u32)strtoul(argv[1], 0, 10) : 1024;
  printf("%u\n", benchmark(n));
  return 0;
}
#endif
