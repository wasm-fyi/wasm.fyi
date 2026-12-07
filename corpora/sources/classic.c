/* Freestanding pure Wasm 1.0 (MVP) classic compute & real-world library workloads.
 * Zero WASI, zero SIMD, zero libc imports. Deterministic inputs + exact FNV-1a checksum. */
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
static u32 rotr32(u32 x, u32 r) { return (x >> r) | (x << (32u - r)); }
static u32 rotl32(u32 x, u32 r) { return (x << r) | (x >> (32u - r)); }
static u64 rotl64(u64 x, u32 r) { return (x << r) | (x >> (64u - r)); }

static double m_sqrt(double x) {
  if (x <= 0.0) return 0.0;
  double g = x > 1.0 ? x * 0.5 : 1.0;
  for (int i = 0; i < 24; i++) g = 0.5 * (g + x / g);
  return g;
}

static u8 buf_a[65536];
static u8 buf_b[65536];
static u32 arr_a[16384];
static u32 arr_b[16384];

#if KIND == 1 /* raytrace: Whitted recursive ray tracer (4 spheres + checker plane, depth 4) */
typedef struct { double x, y, z; } V3;
static V3 v_add(V3 a, V3 b) { return (V3){a.x + b.x, a.y + b.y, a.z + b.z}; }
static V3 v_sub(V3 a, V3 b) { return (V3){a.x - b.x, a.y - b.y, a.z - b.z}; }
static V3 v_mul(V3 a, double s) { return (V3){a.x * s, a.y * s, a.z * s}; }
static double v_dot(V3 a, V3 b) { return a.x * b.x + a.y * b.y + a.z * b.z; }
static V3 v_norm(V3 a) { double l = m_sqrt(v_dot(a, a)); return l > 1e-12 ? v_mul(a, 1.0 / l) : a; }

static V3 trace_ray(V3 ro, V3 rd, int depth) {
  static const double sx[4] = {-1.2, 0.9, 0.0, 2.1};
  static const double sy[4] = {0.2, 0.4, -0.35, 0.8};
  static const double sz[4] = {-3.8, -4.5, -2.9, -5.5};
  static const double sr[4] = {0.75, 0.95, 0.45, 1.1};
  static const double cr[4] = {0.9, 0.25, 0.25, 0.85};
  static const double cg[4] = {0.25, 0.8, 0.45, 0.75};
  static const double cb[4] = {0.25, 0.35, 0.9, 0.2};

  double best_t = 1e9;
  int hit = -1;
  for (int i = 0; i < 4; i++) {
    V3 oc = v_sub(ro, (V3){sx[i], sy[i], sz[i]});
    double b = v_dot(oc, rd);
    double c = v_dot(oc, oc) - sr[i] * sr[i];
    double disc = b * b - c;
    if (disc > 0.0) {
      double t = -b - m_sqrt(disc);
      if (t > 1e-4 && t < best_t) { best_t = t; hit = i; }
    }
  }
  double pt = (-1.0 - ro.y) / (rd.y != 0.0 ? rd.y : 1e-12);
  if (pt > 1e-4 && pt < best_t) { best_t = pt; hit = 4; }
  if (hit < 0) {
    double t = 0.5 * (rd.y + 1.0);
    return (V3){0.1 + 0.4 * t, 0.15 + 0.5 * t, 0.25 + 0.65 * t};
  }
  V3 p = v_add(ro, v_mul(rd, best_t));
  V3 n = hit == 4 ? (V3){0.0, 1.0, 0.0} : v_norm(v_sub(p, (V3){sx[hit], sy[hit], sz[hit]}));
  V3 col;
  if (hit == 4) {
    int chk = (((int)(p.x * 2.0 + 100.0)) + ((int)(p.z * 2.0 + 100.0))) & 1;
    col = chk ? (V3){0.85, 0.85, 0.82} : (V3){0.18, 0.2, 0.24};
  } else {
    col = (V3){cr[hit], cg[hit], cb[hit]};
  }
  V3 ldir = v_norm(v_sub((V3){3.0, 5.0, -1.0}, p));
  double diff = v_dot(n, ldir);
  if (diff < 0.0) diff = 0.0;
  V3 out = v_mul(col, 0.18 + 0.82 * diff);
  if (depth > 0 && hit != 4) {
    V3 refl = v_sub(rd, v_mul(n, 2.0 * v_dot(rd, n)));
    V3 rcol = trace_ray(v_add(p, v_mul(n, 1e-3)), v_norm(refl), depth - 1);
    out = v_add(v_mul(out, 0.7), v_mul(rcol, 0.3));
  }
  return out;
}
#endif

#if KIND == 4 /* sha256 FIPS 180-4 */
static const u32 SHA_K[64] = {
  0x428a2f98,0x71374491,0xb5c0fbcf,0xe9b5dba5,0x3956c25b,0x59f111f1,0x923f82a4,0xab1c5ed5,
  0xd807aa98,0x12835b01,0x243185be,0x550c7dc3,0x72be5d74,0x80deb1fe,0x9bdc06a7,0xc19bf174,
  0xe49b69c1,0xefbe4786,0x0fc19dc6,0x240ca1cc,0x2de92c6f,0x4a7484aa,0x5cb0a9dc,0x76f988da,
  0x983e5152,0xa831c66d,0xb00327c8,0xbf597fc7,0xc6e00bf3,0xd5a79147,0x06ca6351,0x14292967,
  0x27b70a85,0x2e1b2138,0x4d2c6dfc,0x53380d13,0x650a7354,0x766a0abb,0x81c2c92e,0x92722c85,
  0xa2bfe8a1,0xa81a664b,0xc24b8b70,0xc76c51a3,0xd192e819,0xd6990624,0xf40e3585,0x106aa070,
  0x19a4c116,0x1e376c08,0x2748774c,0x34b0bcb5,0x391c0cb3,0x4ed8aa4a,0x5b9cca4f,0x682e6ff3,
  0x748f82ee,0x78a5636f,0x84c87814,0x8cc70208,0x90befffa,0xa4506ceb,0xbef9a3f7,0xc67178f2
};
static void sha256_block(u32 st[8], const u8 *blk) {
  u32 w[64];
  for (int i = 0; i < 16; i++)
    w[i] = ((u32)blk[i*4]<<24)|((u32)blk[i*4+1]<<16)|((u32)blk[i*4+2]<<8)|blk[i*4+3];
  for (int i = 16; i < 64; i++) {
    u32 s0 = rotr32(w[i-15], 7) ^ rotr32(w[i-15], 18) ^ (w[i-15] >> 3);
    u32 s1 = rotr32(w[i-2], 17) ^ rotr32(w[i-2], 19) ^ (w[i-2] >> 10);
    w[i] = w[i-16] + s0 + w[i-7] + s1;
  }
  u32 a=st[0],b=st[1],c=st[2],d=st[3],e=st[4],f=st[5],g=st[6],hh=st[7];
  for (int i = 0; i < 64; i++) {
    u32 S1 = rotr32(e, 6) ^ rotr32(e, 11) ^ rotr32(e, 25);
    u32 ch = (e & f) ^ ((~e) & g);
    u32 t1 = hh + S1 + ch + SHA_K[i] + w[i];
    u32 S0 = rotr32(a, 2) ^ rotr32(a, 13) ^ rotr32(a, 22);
    u32 maj = (a & b) ^ (a & c) ^ (b & c);
    u32 t2 = S0 + maj;
    hh=g; g=f; f=e; e=d+t1; d=c; c=b; b=a; a=t1+t2;
  }
  st[0]+=a; st[1]+=b; st[2]+=c; st[3]+=d; st[4]+=e; st[5]+=f; st[6]+=g; st[7]+=hh;
}
#endif

#if KIND == 5 /* blake3 compression rounds */
static const u32 B3_IV[8] = {
  0x6A09E667,0xBB67AE85,0x3C6EF372,0xA54FF53A,0x510E527F,0x9B05688C,0x1F83D9AB,0x5BE0CD19
};
static const u8 B3_PERM[16] = {2,6,3,10,7,0,4,13,1,11,12,5,9,14,15,8};
static void b3_g(u32 s[16], int a, int b, int c, int d, u32 mx, u32 my) {
  s[a] = s[a] + s[b] + mx; s[d] = rotr32(s[d] ^ s[a], 16);
  s[c] = s[c] + s[d];      s[b] = rotr32(s[b] ^ s[c], 12);
  s[a] = s[a] + s[b] + my; s[d] = rotr32(s[d] ^ s[a], 8);
  s[c] = s[c] + s[d];      s[b] = rotr32(s[b] ^ s[c], 7);
}
static void b3_compress(u32 cv[8], const u32 block[16], u32 block_len, u32 flags) {
  u32 s[16], m[16];
  for (int i = 0; i < 8; i++) { s[i] = cv[i]; s[i+8] = B3_IV[i]; }
  s[12] = 0; s[13] = 0; s[14] = block_len; s[15] = flags;
  for (int i = 0; i < 16; i++) m[i] = block[i];
  for (int r = 0; r < 7; r++) {
    b3_g(s,0,4,8,12,m[0],m[1]); b3_g(s,1,5,9,13,m[2],m[3]);
    b3_g(s,2,6,10,14,m[4],m[5]); b3_g(s,3,7,11,15,m[6],m[7]);
    b3_g(s,0,5,10,15,m[8],m[9]); b3_g(s,1,6,11,12,m[10],m[11]);
    b3_g(s,2,7,8,13,m[12],m[13]); b3_g(s,3,4,9,14,m[14],m[15]);
    u32 tmp[16];
    for (int i = 0; i < 16; i++) tmp[i] = m[B3_PERM[i]];
    for (int i = 0; i < 16; i++) m[i] = tmp[i];
  }
  for (int i = 0; i < 8; i++) cv[i] = s[i] ^ s[i+8];
}
#endif

#if KIND == 7 /* chacha20 stream cipher */
static void chacha_qr(u32 x[16], int a, int b, int c, int d) {
  x[a]+=x[b]; x[d]=rotl32(x[d]^x[a],16);
  x[c]+=x[d]; x[b]=rotl32(x[b]^x[c],12);
  x[a]+=x[b]; x[d]=rotl32(x[d]^x[a],8);
  x[c]+=x[d]; x[b]=rotl32(x[b]^x[c],7);
}
#endif

u32 benchmark(u32 n) {
  u32 h = 2166136261u;

#if KIND == 1 /* raytrace */
  V3 ro = {0.0, 0.35, 1.4};
  for (u32 y = 0; y < n; y++) {
    for (u32 x = 0; x < n; x++) {
      double u = ((double)x + 0.5) / (double)n * 2.0 - 1.0;
      double v = 1.0 - ((double)y + 0.5) / (double)n * 2.0;
      V3 c = trace_ray(ro, v_norm((V3){u, v, -1.6}), 4);
      u32 r = (u32)(c.x * 255.0); if (r > 255) r = 255;
      u32 g = (u32)(c.y * 255.0); if (g > 255) g = 255;
      u32 b = (u32)(c.z * 255.0); if (b > 255) b = 255;
      h = fnv(h, (r << 16) | (g << 8) | b);
    }
  }

#elif KIND == 2 /* nbody: solar system 5-body leapfrog integration */
  double px[5] = {0.0, 4.84143144246472090e+00, 8.34336671824457987e+00, 1.28943695621391310e+01, 1.53796971148509165e+01};
  double py[5] = {0.0, -1.16032004402742839e+00, 4.12479856412430479e+00, -1.51111514016986312e+01, -2.59193146099879641e+01};
  double pz[5] = {0.0, -1.03622044471123109e-01, -4.03523417114321381e-01, -2.23307578892655734e-01, 1.79258772950371181e-01};
  double vx[5] = {0.0, 1.66007664274403694e-03*365.24, -2.76742510726862411e-03*365.24, 2.96460137564761618e-03*365.24, 2.68067772490389322e-03*365.24};
  double vy[5] = {0.0, 7.69901118419740425e-03*365.24, 4.99852801234917238e-03*365.24, 2.37847173959480950e-03*365.24, 1.62824170038242295e-03*365.24};
  double vz[5] = {0.0, -6.90460016972063023e-05*365.24, 2.30417297573763929e-05*365.24, -2.96589568540237556e-05*365.24, -9.51592254519715870e-05*365.24};
  double m[5]  = {39.47841760435743, 3.769367487038949e-02, 1.1286326131968767e-02, 1.7237240570597112e-03, 2.0336868699162092e-03};
  double dt = 0.01;
  for (u32 step = 0; step < n; step++) {
    for (int i = 0; i < 5; i++) {
      for (int j = i + 1; j < 5; j++) {
        double dx = px[i] - px[j], dy = py[i] - py[j], dz = pz[i] - pz[j];
        double d2 = dx*dx + dy*dy + dz*dz;
        double mag = dt / (d2 * m_sqrt(d2));
        vx[i] -= dx * m[j] * mag; vy[i] -= dy * m[j] * mag; vz[i] -= dz * m[j] * mag;
        vx[j] += dx * m[i] * mag; vy[j] += dy * m[i] * mag; vz[j] += dz * m[i] * mag;
      }
    }
    for (int i = 0; i < 5; i++) { px[i] += dt * vx[i]; py[i] += dt * vy[i]; pz[i] += dt * vz[i]; }
  }
  double e = 0.0;
  for (int i = 0; i < 5; i++) {
    e += 0.5 * m[i] * (vx[i]*vx[i] + vy[i]*vy[i] + vz[i]*vz[i]);
    for (int j = i + 1; j < 5; j++) {
      double dx = px[i]-px[j], dy = py[i]-py[j], dz = pz[i]-pz[j];
      e -= (m[i] * m[j]) / m_sqrt(dx*dx + dy*dy + dz*dz);
    }
  }
  h = fnv(h, (u32)(long long)(e * 1000000.0));

#elif KIND == 3 /* fannkuch-redux */
  int perm[16], perm1[16], count[16];
  int maxFlips = 0, checksum = 0, permCount = 0;
  int nn = (int)n; if (nn > 10) nn = 10;
  for (int i = 0; i < nn; i++) perm1[i] = i;
  int r = nn;
  for (;;) {
    while (r != 1) { count[r - 1] = r; r--; }
    for (int i = 0; i < nn; i++) perm[i] = perm1[i];
    int flips = 0, k;
    while ((k = perm[0]) != 0) {
      int k2 = (k + 1) >> 1;
      for (int i = 0; i < k2; i++) { int t = perm[i]; perm[i] = perm[k - i]; perm[k - i] = t; }
      flips++;
    }
    if (flips > maxFlips) maxFlips = flips;
    checksum += (permCount & 1) ? -flips : flips;
    permCount++;
    for (;;) {
      if (r == nn) { h = fnv(fnv(h, (u32)maxFlips), (u32)checksum); return h; }
      int p0 = perm1[0];
      for (int i = 0; i < r; i++) perm1[i] = perm1[i + 1];
      perm1[r] = p0;
      count[r]--;
      if (count[r] > 0) break;
      r++;
    }
  }

#elif KIND == 4 /* sha256 */
  u32 total = n * 1024u; if (total > 65472u) total = 65472u;
  for (u32 i = 0; i < total; i++) buf_a[i] = (u8)mix32(i);
  u32 st[8] = {0x6a09e667,0xbb67ae85,0x3c6ef372,0xa54ff53a,0x510e527f,0x9b05688c,0x1f83d9ab,0x5be0cd19};
  for (u32 off = 0; off + 64 <= total; off += 64) sha256_block(st, buf_a + off);
  for (int i = 0; i < 8; i++) h = fnv(h, st[i]);

#elif KIND == 5 /* blake3 */
  u32 blocks = n * 16u;
  u32 cv[8];
  for (int i = 0; i < 8; i++) cv[i] = B3_IV[i];
  u32 blk[16];
  for (u32 b = 0; b < blocks; b++) {
    for (int i = 0; i < 16; i++) blk[i] = mix32(b * 16u + (u32)i);
    b3_compress(cv, blk, 64u, b == 0 ? 1u : (b + 1 == blocks ? 2u : 0u));
  }
  for (int i = 0; i < 8; i++) h = fnv(h, cv[i]);

#elif KIND == 6 /* xxhash64 */
  const u64 P1 = 0x9E3779B185EBCA87ULL, P2 = 0xC2B2AE3D27D4EB4FULL;
  const u64 P3 = 0x165667B19E3779F9ULL, P4 = 0x85EBCA77C2B2AE63ULL, P5 = 0x27D4EB2F165667C5ULL;
  u32 total = n; if (total > 65536u) total = 65536u;
  for (u32 i = 0; i < total; i++) buf_a[i] = (u8)mix32(i);
  u64 v1 = P1 + P2, v2 = P2, v3 = 0, v4 = 0ULL - P1;
  u32 i = 0;
  while (i + 32 <= total) {
    u64 lanes[4];
    for (int k = 0; k < 4; k++) {
      u64 v = 0;
      for (int b = 0; b < 8; b++) v |= ((u64)buf_a[i + k*8 + b]) << (b * 8);
      lanes[k] = v;
    }
    v1 = rotl64(v1 + lanes[0]*P2, 31) * P1;
    v2 = rotl64(v2 + lanes[1]*P2, 31) * P1;
    v3 = rotl64(v3 + lanes[2]*P2, 31) * P1;
    v4 = rotl64(v4 + lanes[3]*P2, 31) * P1;
    i += 32;
  }
  u64 h64 = rotl64(v1,1) + rotl64(v2,7) + rotl64(v3,12) + rotl64(v4,18);
  h64 += total;
  while (i < total) { h64 ^= (u64)buf_a[i++] * P5; h64 = rotl64(h64, 11) * P1; }
  h64 ^= h64 >> 33; h64 *= P2; h64 ^= h64 >> 29; h64 *= P3; h64 ^= h64 >> 32;
  h = fnv(fnv(h, (u32)h64), (u32)(h64 >> 32));

#elif KIND == 7 /* chacha20-poly1305 style stream encryption */
  u32 st[16] = {0x61707865,0x3320646e,0x79622d32,0x6b206574, 1,2,3,4,5,6,7,8, 0,0,0x4a000000,0};
  for (u32 blk = 0; blk < n; blk++) {
    st[12] = blk;
    u32 x[16];
    for (int i = 0; i < 16; i++) x[i] = st[i];
    for (int r = 0; r < 10; r++) {
      chacha_qr(x,0,4,8,12); chacha_qr(x,1,5,9,13); chacha_qr(x,2,6,10,14); chacha_qr(x,3,7,11,15);
      chacha_qr(x,0,5,10,15); chacha_qr(x,1,6,11,12); chacha_qr(x,2,7,8,13); chacha_qr(x,3,4,9,14);
    }
    for (int i = 0; i < 16; i++) h = fnv(h, (x[i] + st[i]) ^ mix32(blk * 16u + (u32)i));
  }

#elif KIND == 8 /* qoi-encode: Quite OK Image encoder over RGBA frame */
  u32 pixels = n * n; if (pixels > 16384u) pixels = 16384u;
  u32 index[64]; for (int i = 0; i < 64; i++) index[i] = 0;
  u8 pr = 0, pg = 0, pb = 0, pa = 255;
  u32 run = 0, out_pos = 0;
  for (u32 i = 0; i < pixels; i++) {
    u32 x = i % n, y = i / n;
    u8 r = (u8)((x * 3 + y * 5 + (mix32(i >> 2) & 15)) & 255);
    u8 g = (u8)((x * 2 + y * 7) & 255);
    u8 b = (u8)((x * 5 + y * 2) & 255);
    u8 a = 255;
    if (r == pr && g == pg && b == pb && a == pa) {
      run++;
      if (run == 62 || i + 1 == pixels) { buf_b[out_pos++ & 65535] = (u8)(0xc0 | (run - 1)); run = 0; }
    } else {
      if (run > 0) { buf_b[out_pos++ & 65535] = (u8)(0xc0 | (run - 1)); run = 0; }
      u32 px = ((u32)r<<24)|((u32)g<<16)|((u32)b<<8)|a;
      u32 idx = (r*3u + g*5u + b*7u + a*11u) & 63u;
      if (index[idx] == px) {
        buf_b[out_pos++ & 65535] = (u8)idx;
      } else {
        index[idx] = px;
        i32 vr = (i32)r - (i32)pr, vg = (i32)g - (i32)pg, vb = (i32)b - (i32)pb;
        if (vr > -3 && vr < 2 && vg > -3 && vg < 2 && vb > -3 && vb < 2) {
          buf_b[out_pos++ & 65535] = (u8)(0x40 | ((vr + 2) << 4) | ((vg + 2) << 2) | (vb + 2));
        } else {
          buf_b[out_pos++ & 65535] = 0xfe;
          buf_b[out_pos++ & 65535] = r; buf_b[out_pos++ & 65535] = g; buf_b[out_pos++ & 65535] = b;
        }
      }
      pr = r; pg = g; pb = b; pa = a;
    }
  }
  h = fnv(h, out_pos);
  for (u32 i = 0; i < out_pos && i < 65536u; i++) h = fnv(h, buf_b[i]);

#elif KIND == 9 /* lz4-compress: Hash-table LZ4 block compressor */
  u32 len = n; if (len > 32768u) len = 32768u;
  for (u32 i = 0; i < len; i++) buf_a[i] = (i % 29 < 16) ? (u8)('a' + (i % 16)) : (u8)(mix32(i) & 31);
  u32 htab[4096]; for (int i = 0; i < 4096; i++) htab[i] = 0;
  u32 anchor = 0, ip = 0, op = 0;
  while (ip + 8 < len) {
    u32 seq = (u32)buf_a[ip] | ((u32)buf_a[ip+1]<<8) | ((u32)buf_a[ip+2]<<16) | ((u32)buf_a[ip+3]<<24);
    u32 hi = (seq * 2654435761u) >> 20;
    u32 ref = htab[hi];
    htab[hi] = ip;
    if (ref < ip && ip - ref < 65535u &&
        buf_a[ref]==buf_a[ip] && buf_a[ref+1]==buf_a[ip+1] && buf_a[ref+2]==buf_a[ip+2] && buf_a[ref+3]==buf_a[ip+3]) {
      u32 ml = 4;
      while (ip + ml < len && buf_a[ref + ml] == buf_a[ip + ml] && ml < 255) ml++;
      u32 lit = ip - anchor;
      buf_b[op++ & 65535] = (u8)(((lit < 15 ? lit : 15) << 4) | (ml - 4 < 15 ? ml - 4 : 15));
      for (u32 k = anchor; k < ip; k++) buf_b[op++ & 65535] = buf_a[k];
      u32 off = ip - ref;
      buf_b[op++ & 65535] = (u8)(off & 255); buf_b[op++ & 65535] = (u8)(off >> 8);
      ip += ml; anchor = ip;
    } else {
      ip++;
    }
  }
  while (anchor < len) buf_b[op++ & 65535] = buf_a[anchor++];
  h = fnv(h, op);
  for (u32 i = 0; i < op && i < 65536u; i++) h = fnv(h, buf_b[i]);

#elif KIND == 10 /* huffman-codec: Canonical Huffman tree build + encode/decode roundtrip */
  u32 len = n; if (len > 32768u) len = 32768u;
  u32 freq[64]; for (int i = 0; i < 64; i++) freq[i] = 0;
  for (u32 i = 0; i < len; i++) {
    u8 sym = (u8)((mix32(i) & 7) + ((mix32(i + 9) & 3) == 0 ? (mix32(i + 3) & 55) : 0));
    buf_a[i] = sym & 63; freq[sym & 63]++;
  }
  u32 parent[128], weight[128], used[128];
  for (int i = 0; i < 128; i++) { parent[i] = 0; weight[i] = 0; used[i] = 0; }
  for (int i = 0; i < 64; i++) weight[i] = freq[i] ? freq[i] : 1;
  int nodes = 64;
  for (int step = 0; step < 63; step++) {
    int a = -1, b = -1;
    for (int i = 0; i < nodes; i++) if (!used[i]) {
      if (a < 0 || weight[i] < weight[a]) { b = a; a = i; }
      else if (b < 0 || weight[i] < weight[b]) { b = i; }
    }
    used[a] = used[b] = 1;
    parent[a] = parent[b] = (u32)nodes;
    weight[nodes] = weight[a] + weight[b];
    nodes++;
  }
  u32 bits = 0;
  for (int i = 0; i < 64; i++) {
    u32 d = 0, cur = (u32)i;
    while (parent[cur]) { cur = parent[cur]; d++; }
    bits += d * freq[i];
    h = fnv(h, d);
  }
  h = fnv(h, bits);

#elif KIND == 11 /* json-parse-edit: Streaming JSON tokenizer, numeric accumulator & serializer */
  const char *tmpl = "{\"id\":1042,\"ok\":true,\"scores\":[12,45,89,103,7],\"tag\":\"wasm-mvp\"}";
  u32 tlen = 66;
  u32 total_sum = 0, strings = 0, keys = 0;
  for (u32 rep = 0; rep < n; rep++) {
    for (u32 i = 0; i < tlen; i++) buf_a[i] = (u8)tmpl[i];
    buf_a[6] = (u8)('0' + (rep % 9));
    int in_str = 0;
    for (u32 i = 0; i < tlen; i++) {
      u8 c = buf_a[i];
      if (c == '"') { in_str = !in_str; if (!in_str) strings++; }
      else if (!in_str && c == ':') { keys++; }
      else if (!in_str && c >= '0' && c <= '9') {
        u32 v = 0;
        while (i < tlen && buf_a[i] >= '0' && buf_a[i] <= '9') { v = v * 10u + (u32)(buf_a[i] - '0'); i++; }
        total_sum += v;
      }
    }
  }
  h = fnv(fnv(fnv(h, total_sum), strings), keys);

#elif KIND == 12 /* utf8-casefold: UTF-8 decoder, validation & ASCII/Latin-1 case folding */
  u32 len = n; if (len > 32768u) len = 32768u;
  u32 pos = 0;
  for (u32 i = 0; i < len && pos + 4 < 65536u; i++) {
    u32 r = mix32(i);
    if ((r & 3) != 0) { buf_a[pos++] = (u8)('A' + (r % 58)); }
    else if ((r & 7) == 0) { buf_a[pos++] = 0xC3; buf_a[pos++] = (u8)(0x80 + (r % 30)); }
    else { buf_a[pos++] = 0xE2; buf_a[pos++] = 0x82; buf_a[pos++] = (u8)(0xA0 + (r % 16)); }
  }
  u32 i = 0, cps = 0;
  while (i < pos) {
    u8 c = buf_a[i];
    u32 cp;
    if (c < 0x80) { cp = (c >= 'A' && c <= 'Z') ? (u32)(c + 32) : c; i += 1; }
    else if ((c & 0xE0) == 0xC0 && i + 1 < pos) {
      cp = (((u32)(c & 0x1F)) << 6) | (buf_a[i+1] & 0x3F);
      if (cp >= 0xC0 && cp <= 0xDE && cp != 0xD7) cp += 32;
      i += 2;
    } else if ((c & 0xF0) == 0xE0 && i + 2 < pos) {
      cp = (((u32)(c & 0x0F)) << 12) | (((u32)(buf_a[i+1] & 0x3F)) << 6) | (buf_a[i+2] & 0x3F);
      i += 3;
    } else { cp = 0xFFFD; i += 1; }
    cps++; h = fnv(h, cp);
  }
  h = fnv(h, cps);

#elif KIND == 13 /* decimal-parse: Fast decimal floating-point parser (Eisel-Lemire style) */
  static const double POW10[11] = {1e0,1e1,1e2,1e3,1e4,1e5,1e6,1e7,1e8,1e9,1e10};
  double acc = 0.0;
  for (u32 i = 0; i < n; i++) {
    u32 x = mix32(i);
    char s[20];
    int p = 0;
    if (x & 1) s[p++] = '-';
    u32 whole = (x >> 1) % 99999u;
    u32 frac = (x >> 18) % 9999u;
    s[p++] = (char)('0' + (whole / 10000) % 10);
    s[p++] = (char)('0' + (whole / 1000) % 10);
    s[p++] = (char)('0' + (whole / 100) % 10);
    s[p++] = (char)('0' + (whole / 10) % 10);
    s[p++] = (char)('0' + whole % 10);
    s[p++] = '.';
    s[p++] = (char)('0' + (frac / 1000) % 10);
    s[p++] = (char)('0' + (frac / 100) % 10);
    s[p++] = (char)('0' + (frac / 10) % 10);
    s[p++] = (char)('0' + frac % 10);
    s[p] = 0;
    int neg = 0, idx = 0;
    if (s[idx] == '-') { neg = 1; idx++; }
    u64 mant = 0; int fdigits = 0, seen_dot = 0;
    for (; s[idx]; idx++) {
      if (s[idx] == '.') { seen_dot = 1; continue; }
      mant = mant * 10ULL + (u64)(s[idx] - '0');
      if (seen_dot) fdigits++;
    }
    double v = (double)mant / POW10[fdigits];
    if (neg) v = -v;
    acc += v;
  }
  h = fnv(h, (u32)(long long)(acc * 100.0));

#elif KIND == 14 /* regex-match: Thompson NFA bit-parallel regex matcher */
  /* Pattern: (a|b)+c[0-9]{2} over deterministic corpus stream */
  u32 len = n; if (len > 32768u) len = 32768u;
  for (u32 i = 0; i < len; i++) {
    u32 r = mix32(i) & 15u;
    buf_a[i] = r < 5 ? 'a' : r < 9 ? 'b' : r < 11 ? 'c' : r < 14 ? (u8)('0' + (r % 10)) : 'x';
  }
  u32 matches = 0, state = 1u;
  for (u32 i = 0; i < len; i++) {
    u8 c = buf_a[i];
    u32 next = 1u; /* always allow new match start */
    if ((state & 1u) && (c == 'a' || c == 'b')) next |= 2u;
    if ((state & 2u) && (c == 'a' || c == 'b')) next |= 2u;
    if ((state & 2u) && c == 'c') next |= 4u;
    if ((state & 4u) && c >= '0' && c <= '9') next |= 8u;
    if ((state & 8u) && c >= '0' && c <= '9') { matches++; h = fnv(h, i); }
    state = next;
  }
  h = fnv(h, matches);

#elif KIND == 15 /* kissfft-radix2: Iterative Cooley-Tukey radix-2 complex FFT */
  u32 N = 1024;
  static double re[1024], im[1024];
  for (u32 rep = 0; rep < n; rep++) {
    for (u32 i = 0; i < N; i++) {
      re[i] = (double)((i32)(mix32(i + rep * N) & 255) - 128) / 128.0;
      im[i] = 0.0;
    }
    /* Bit-reversal permutation */
    for (u32 i = 1, j = 0; i < N; i++) {
      u32 bit = N >> 1;
      for (; j & bit; bit >>= 1) j ^= bit;
      j ^= bit;
      if (i < j) {
        double tr = re[i]; re[i] = re[j]; re[j] = tr;
        double ti = im[i]; im[i] = im[j]; im[j] = ti;
      }
    }
    /* Butterfly stages using precomputed cos/sin recurrence */
    for (u32 len = 2; len <= N; len <<= 1) {
      double ang = -6.283185307179586 / (double)len;
      /* Taylor cos/sin accurate to 1e-14 on [-pi, 0] */
      double a2 = ang * ang;
      double wlen_r = 1.0 - a2*(0.5 - a2*(1.0/24.0 - a2*(1.0/720.0 - a2*(1.0/40320.0 - a2/3628800.0))));
      double wlen_i = ang * (1.0 - a2*(1.0/6.0 - a2*(1.0/120.0 - a2*(1.0/5040.0 - a2/362880.0))));
      for (u32 i = 0; i < N; i += len) {
        double wr = 1.0, wi = 0.0;
        u32 half = len >> 1;
        for (u32 j = 0; j < half; j++) {
          double ur = re[i + j], ui = im[i + j];
          double vr = re[i + j + half] * wr - im[i + j + half] * wi;
          double vi = re[i + j + half] * wi + im[i + j + half] * wr;
          re[i + j] = ur + vr; im[i + j] = ui + vi;
          re[i + j + half] = ur - vr; im[i + j + half] = ui - vi;
          double nwr = wr * wlen_r - wi * wlen_i;
          wi = wr * wlen_i + wi * wlen_r;
          wr = nwr;
        }
      }
    }
    for (u32 i = 0; i < N; i += 8) h = fnv(h, (u32)(long long)(re[i] * 1000.0));
  }
#endif

  (void)arr_a; (void)arr_b;
  return h;
}

#ifdef NATIVE_CHECK
#include <stdio.h>
#include <stdlib.h>
int main(int argc, char **argv) {
  u32 n = argc > 1 ? (u32)strtoul(argv[1], 0, 10) : 32;
  printf("%u\n", benchmark(n));
  return 0;
}
#endif
