/* Freestanding pure Wasm 1.0 (MVP) PolyBench/C scientific & linear-algebra kernels.
 * Zero WASI, zero libc imports, deterministic initialization and FNV-1a output checksum.
 * Compile natively with -DNATIVE_CHECK to generate/verify the independent native reference oracle. */
typedef unsigned int u32;
typedef unsigned long long u64;
typedef unsigned char u8;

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

static double m_sqrt(double x) {
  if (x <= 0.0) return 0.0;
  double g = x > 1.0 ? x * 0.5 : 1.0;
  for (int i = 0; i < 24; i++) g = 0.5 * (g + x / g);
  return g;
}

static u32 fnv_mix(u32 h, u32 x) { return (h ^ x) * 16777619u; }
static u32 fnv_f64(u32 h, double v) {
  /* Quantize to fixed integer units to avoid ULP formatting differences while preserving full data flow. */
  long long q = (long long)(v * 1000.0);
  h = fnv_mix(h, (u32)((u64)q & 0xffffffffu));
  h = fnv_mix(h, (u32)(((u64)q >> 32) & 0xffffffffu));
  return h;
}

#define PB_MAX 64
static double A[PB_MAX * PB_MAX];
static double B[PB_MAX * PB_MAX];
static double C[PB_MAX * PB_MAX];
static double D[PB_MAX * PB_MAX];
static double V1[PB_MAX];
static double V2[PB_MAX];
static double V3[PB_MAX];
static int IMat[PB_MAX * PB_MAX];

u32 benchmark(u32 n) {
  if (n > PB_MAX) n = PB_MAX;
  u32 h = 2166136261u;

#if KIND == 1 /* polybench-gemm: C = alpha * A * B + beta * C */
  double alpha = 1.5, beta = 1.2;
  for (u32 i = 0; i < n; i++) {
    for (u32 j = 0; j < n; j++) {
      C[i * n + j] = (double)((i * j + 1) % n) / (double)n;
      A[i * n + j] = (double)(i * (j + 1) % n) / (double)n;
      B[i * n + j] = (double)(i * (j + 2) % n) / (double)n;
    }
  }
  for (u32 i = 0; i < n; i++) {
    for (u32 j = 0; j < n; j++) C[i * n + j] *= beta;
    for (u32 k = 0; k < n; k++) {
      double aik = alpha * A[i * n + k];
      for (u32 j = 0; j < n; j++) C[i * n + j] += aik * B[k * n + j];
    }
  }
  for (u32 i = 0; i < n * n; i++) h = fnv_f64(h, C[i]);

#elif KIND == 2 /* polybench-cholesky: SPD matrix Cholesky factorization */
  for (u32 i = 0; i < n; i++) {
    for (u32 j = 0; j <= i; j++) A[i * n + j] = (double)(-(int)(j % n)) / (double)n + 1.0;
    for (u32 j = i + 1; j < n; j++) A[i * n + j] = 0.0;
    A[i * n + i] = 1.0;
  }
  for (u32 r = 0; r < n; r++)
    for (u32 s = 0; s < n; s++) B[r * n + s] = 0.0;
  for (u32 t = 0; t < n; t++)
    for (u32 r = 0; r < n; r++)
      for (u32 s = 0; s < n; s++)
        B[r * n + s] += A[r * n + t] * A[s * n + t];
  for (u32 i = 0; i < n * n; i++) A[i] = B[i];
  for (u32 i = 0; i < n; i++) {
    for (u32 j = 0; j < i; j++) {
      double sum = A[i * n + j];
      for (u32 k = 0; k < j; k++) sum -= A[i * n + k] * A[j * n + k];
      A[i * n + j] = sum / A[j * n + j];
    }
    double diag = A[i * n + i];
    for (u32 k = 0; k < i; k++) diag -= A[i * n + k] * A[i * n + k];
    A[i * n + i] = m_sqrt(diag);
  }
  for (u32 i = 0; i < n; i++)
    for (u32 j = 0; j <= i; j++) h = fnv_f64(h, A[i * n + j]);

#elif KIND == 3 /* polybench-gramschmidt: Modified Gram-Schmidt QR decomposition */
  for (u32 i = 0; i < n; i++)
    for (u32 j = 0; j < n; j++) {
      A[i * n + j] = (double)((((i * j) % n) / (double)n) * 100.0 + 10.0);
      if (i == j) A[i * n + j] += 20.0;
      B[i * n + j] = 0.0;
      C[i * n + j] = 0.0;
    }
  for (u32 k = 0; k < n; k++) {
    double nrm = 0.0;
    for (u32 i = 0; i < n; i++) nrm += A[i * n + k] * A[i * n + k];
    B[k * n + k] = m_sqrt(nrm);
    for (u32 i = 0; i < n; i++) C[i * n + k] = A[i * n + k] / B[k * n + k];
    for (u32 j = k + 1; j < n; j++) {
      double rkj = 0.0;
      for (u32 i = 0; i < n; i++) rkj += C[i * n + k] * A[i * n + j];
      B[k * n + j] = rkj;
      for (u32 i = 0; i < n; i++) A[i * n + j] -= C[i * n + k] * rkj;
    }
  }
  for (u32 i = 0; i < n * n; i++) h = fnv_f64(h, B[i] + C[i]);

#elif KIND == 4 /* polybench-lu: Dense LU decomposition without pivoting */
  for (u32 i = 0; i < n; i++) {
    for (u32 j = 0; j < n; j++) {
      A[i * n + j] = (double)((i * j + 1) % n) / (double)n;
      if (i == j) A[i * n + j] += (double)n;
    }
  }
  for (u32 i = 0; i < n; i++) {
    for (u32 j = 0; j < i; j++) {
      double sum = A[i * n + j];
      for (u32 k = 0; k < j; k++) sum -= A[i * n + k] * A[k * n + j];
      A[i * n + j] = sum / A[j * n + j];
    }
    for (u32 j = i; j < n; j++) {
      double sum = A[i * n + j];
      for (u32 k = 0; k < i; k++) sum -= A[i * n + k] * A[k * n + j];
      A[i * n + j] = sum;
    }
  }
  for (u32 i = 0; i < n * n; i++) h = fnv_f64(h, A[i]);

#elif KIND == 5 /* polybench-durbin: Levinson-Durbin Toeplitz solver */
  for (u32 i = 0; i < n; i++) V1[i] = (double)(n + 1 - i) / (double)(n * 2);
  V2[0] = -V1[0];
  double beta = 1.0, alpha = -V1[0];
  for (u32 k = 1; k < n; k++) {
    beta = (1.0 - alpha * alpha) * beta;
    double sum = 0.0;
    for (u32 i = 0; i < k; i++) sum += V1[k - i - 1] * V2[i];
    alpha = -(V1[k] + sum) / beta;
    for (u32 i = 0; i < k; i++) V3[i] = V2[i] + alpha * V2[k - i - 1];
    for (u32 i = 0; i < k; i++) V2[i] = V3[i];
    V2[k] = alpha;
  }
  for (u32 i = 0; i < n; i++) h = fnv_f64(h, V2[i]);

#elif KIND == 6 /* polybench-trisolv: Lower-triangular forward substitution */
  for (u32 i = 0; i < n; i++) {
    V1[i] = (double)(i + 1) / (double)n;
    V2[i] = 0.0;
    for (u32 j = 0; j <= i; j++) A[i * n + j] = (double)((i + n - j + 1) * 2) / (double)n;
  }
  for (u32 rep = 0; rep < 32; rep++) {
    for (u32 i = 0; i < n; i++) {
      double x = V1[i];
      for (u32 j = 0; j < i; j++) x -= A[i * n + j] * V2[j];
      V2[i] = x / A[i * n + i];
    }
    V1[rep % n] += V2[n - 1] * 0.0001;
  }
  for (u32 i = 0; i < n; i++) h = fnv_f64(h, V2[i]);

#elif KIND == 7 /* polybench-adi: Alternating Direction Implicit 2D PDE solver */
  for (u32 i = 0; i < n; i++)
    for (u32 j = 0; j < n; j++) A[i * n + j] = (double)(i + n - j) / (double)n;
  double dx = 1.0 / (double)n, dy = dx, dt = 1.0 / 10.0;
  double mul1 = 2.0 * dt / (dx * dx), mul2 = 1.0 * dt / (dy * dy);
  double a = -mul1 / 2.0, b = 1.0 + mul1, c = a;
  double d = -mul2 / 2.0, e = 1.0 + mul2, f = d;
  for (u32 t = 0; t < 8; t++) {
    for (u32 i = 1; i + 1 < n; i++) {
      B[i * n + 0] = 1.0;
      C[i * n + 0] = 0.0;
      D[i * n + 0] = 1.0;
      for (u32 j = 1; j + 1 < n; j++) {
        C[i * n + j] = -c / (a * C[i * n + j - 1] + b);
        D[i * n + j] = (-d * A[i * n + j - 1] + (1.0 + 2.0 * d) * A[i * n + j] - f * A[i * n + j + 1] - a * D[i * n + j - 1]) / (a * C[i * n + j - 1] + b);
      }
      B[i * n + n - 1] = 1.0;
      for (int j = (int)n - 2; j >= 1; j--) B[i * n + j] = C[i * n + j] * B[i * n + j + 1] + D[i * n + j];
    }
    for (u32 i = 1; i + 1 < n; i++) {
      A[i * n + 0] = 1.0;
      C[i * n + 0] = 0.0;
      D[i * n + 0] = 1.0;
      for (u32 j = 1; j + 1 < n; j++) {
        C[i * n + j] = -f / (d * C[i * n + j - 1] + e);
        D[i * n + j] = (-a * B[(i - 1) * n + j] + (1.0 + 2.0 * a) * B[i * n + j] - c * B[(i + 1) * n + j] - d * D[i * n + j - 1]) / (d * C[i * n + j - 1] + e);
      }
      A[i * n + n - 1] = 1.0;
      for (int j = (int)n - 2; j >= 1; j--) A[i * n + j] = C[i * n + j] * A[i * n + j + 1] + D[i * n + j];
    }
  }
  for (u32 i = 0; i < n * n; i++) h = fnv_f64(h, A[i]);

#elif KIND == 8 /* polybench-fdtd-2d: 2D Finite Difference Time Domain EM wave */
  for (u32 i = 0; i < n; i++)
    for (u32 j = 0; j < n; j++) {
      A[i * n + j] = (double)(i * (j + 1)) / (double)n;
      B[i * n + j] = (double)(i * (j + 2)) / (double)n;
      C[i * n + j] = (double)(i * (j + 3)) / (double)n;
    }
  for (u32 t = 0; t < 20; t++) {
    for (u32 j = 0; j < n; j++) B[j] = (double)t;
    for (u32 i = 1; i < n; i++)
      for (u32 j = 0; j < n; j++) B[i * n + j] -= 0.5 * (C[i * n + j] - C[(i - 1) * n + j]);
    for (u32 i = 0; i < n; i++)
      for (u32 j = 1; j < n; j++) A[i * n + j] -= 0.5 * (C[i * n + j] - C[i * n + j - 1]);
    for (u32 i = 0; i + 1 < n; i++)
      for (u32 j = 0; j + 1 < n; j++)
        C[i * n + j] -= 0.7 * (A[i * n + j + 1] - A[i * n + j] + B[(i + 1) * n + j] - B[i * n + j]);
  }
  for (u32 i = 0; i < n * n; i++) h = fnv_f64(h, C[i]);

#elif KIND == 9 /* polybench-jacobi-2d: 2D 5-point Jacobi iterative stencil */
  for (u32 i = 0; i < n; i++)
    for (u32 j = 0; j < n; j++) {
      A[i * n + j] = ((double)i * (j + 2) + 2.0) / (double)n;
      B[i * n + j] = ((double)i * (j + 3) + 3.0) / (double)n;
    }
  for (u32 t = 0; t < 25; t++) {
    for (u32 i = 1; i + 1 < n; i++)
      for (u32 j = 1; j + 1 < n; j++)
        B[i * n + j] = 0.2 * (A[i * n + j] + A[i * n + j - 1] + A[i * n + j + 1] + A[(i + 1) * n + j] + A[(i - 1) * n + j]);
    for (u32 i = 1; i + 1 < n; i++)
      for (u32 j = 1; j + 1 < n; j++)
        A[i * n + j] = 0.2 * (B[i * n + j] + B[i * n + j - 1] + B[i * n + j + 1] + B[(i + 1) * n + j] + B[(i - 1) * n + j]);
  }
  for (u32 i = 0; i < n * n; i++) h = fnv_f64(h, A[i]);

#elif KIND == 10 /* polybench-seidel-2d: 2D 9-point Gauss-Seidel stencil */
  for (u32 i = 0; i < n; i++)
    for (u32 j = 0; j < n; j++) A[i * n + j] = ((double)i * (j + 2) + 2.0) / (double)n;
  for (u32 t = 0; t < 20; t++) {
    for (u32 i = 1; i + 1 < n; i++)
      for (u32 j = 1; j + 1 < n; j++)
        A[i * n + j] = (A[(i - 1) * n + j - 1] + A[(i - 1) * n + j] + A[(i - 1) * n + j + 1] +
                        A[i * n + j - 1] + A[i * n + j] + A[i * n + j + 1] +
                        A[(i + 1) * n + j - 1] + A[(i + 1) * n + j] + A[(i + 1) * n + j + 1]) / 9.0;
  }
  for (u32 i = 0; i < n * n; i++) h = fnv_f64(h, A[i]);

#elif KIND == 11 /* polybench-floyd-warshall: All-pairs shortest paths */
  for (u32 i = 0; i < n; i++)
    for (u32 j = 0; j < n; j++) {
      int v = (int)((i * j) % 7 + 1);
      if ((i + j) % 13 == 0 || (i + j) % 7 == 0 || (i + j) % 11 == 0) v = 999;
      if (i == j) v = 0;
      IMat[i * n + j] = v;
    }
  for (u32 k = 0; k < n; k++)
    for (u32 i = 0; i < n; i++)
      for (u32 j = 0; j < n; j++) {
        int cand = IMat[i * n + k] + IMat[k * n + j];
        if (cand < IMat[i * n + j]) IMat[i * n + j] = cand;
      }
  for (u32 i = 0; i < n * n; i++) h = fnv_mix(h, (u32)IMat[i]);

#elif KIND == 12 /* polybench-correlation: Pearson correlation matrix */
  for (u32 i = 0; i < n; i++)
    for (u32 j = 0; j < n; j++) A[i * n + j] = (double)(i * j) / (double)n + (double)i;
  for (u32 j = 0; j < n; j++) {
    double mean = 0.0;
    for (u32 i = 0; i < n; i++) mean += A[i * n + j];
    mean /= (double)n;
    V1[j] = mean;
    double std = 0.0;
    for (u32 i = 0; i < n; i++) { double d = A[i * n + j] - mean; std += d * d; }
    std = m_sqrt(std / (double)n);
    V2[j] = std <= 0.1 ? 1.0 : std;
  }
  double sqn = m_sqrt((double)n);
  for (u32 i = 0; i < n; i++)
    for (u32 j = 0; j < n; j++) A[i * n + j] = (A[i * n + j] - V1[j]) / (sqn * V2[j]);
  for (u32 i = 0; i < n; i++) {
    B[i * n + i] = 1.0;
    for (u32 j = i + 1; j < n; j++) {
      double s = 0.0;
      for (u32 k = 0; k < n; k++) s += A[k * n + i] * A[k * n + j];
      B[i * n + j] = s;
      B[j * n + i] = s;
    }
  }
  for (u32 i = 0; i < n * n; i++) h = fnv_f64(h, B[i]);

#elif KIND == 13 /* polybench-deriche: 2D recursive Deriche edge filter */
  for (u32 i = 0; i < n; i++)
    for (u32 j = 0; j < n; j++) A[i * n + j] = (double)((313 * i + 991 * j) % 65536) / 65535.0;
  double alpha = 0.25;
  double e_a = 0.7788007830714049; /* exp(-0.25) */
  double e_2a = e_a * e_a;
  double k = (1.0 - e_a) * (1.0 - e_a) / (1.0 + 2.0 * alpha * e_a - e_2a);
  double a1 = k, a2 = k * e_a * (alpha - 1.0), a3 = k * e_a * (alpha + 1.0), a4 = -k * e_2a;
  double b1 = 2.0 * e_a, b2 = -e_2a;
  for (u32 i = 0; i < n; i++) {
    double ym1 = 0, ym2 = 0, xm1 = 0;
    for (u32 j = 0; j < n; j++) {
      double y = a1 * A[i * n + j] + a2 * xm1 + b1 * ym1 + b2 * ym2;
      B[i * n + j] = y; xm1 = A[i * n + j]; ym2 = ym1; ym1 = y;
    }
    double yp1 = 0, yp2 = 0, xp1 = 0, xp2 = 0;
    for (int j = (int)n - 1; j >= 0; j--) {
      double y = a3 * xp1 + a4 * xp2 + b1 * yp1 + b2 * yp2;
      C[i * n + j] = y; xp2 = xp1; xp1 = A[i * n + j]; yp2 = yp1; yp1 = y;
    }
    for (u32 j = 0; j < n; j++) D[i * n + j] = B[i * n + j] + C[i * n + j];
  }
  for (u32 j = 0; j < n; j++) {
    double tm1 = 0, ym1 = 0, ym2 = 0;
    for (u32 i = 0; i < n; i++) {
      double y = a1 * D[i * n + j] + a2 * tm1 + b1 * ym1 + b2 * ym2;
      B[i * n + j] = y; tm1 = D[i * n + j]; ym2 = ym1; ym1 = y;
    }
    double tp1 = 0, tp2 = 0, yp1 = 0, yp2 = 0;
    for (int i = (int)n - 1; i >= 0; i--) {
      double y = a3 * tp1 + a4 * tp2 + b1 * yp1 + b2 * yp2;
      C[i * n + j] = y; tp2 = tp1; tp1 = D[i * n + j]; yp2 = yp1; yp1 = y;
    }
    for (u32 i = 0; i < n; i++) A[i * n + j] = B[i * n + j] + C[i * n + j];
  }
  for (u32 i = 0; i < n * n; i++) h = fnv_f64(h, A[i]);

#elif KIND == 14 /* polybench-nussinov: RNA secondary structure folding DP */
  int seq[PB_MAX];
  for (u32 i = 0; i < n; i++) seq[i] = (int)((i + 1) % 4);
  for (u32 i = 0; i < n * n; i++) IMat[i] = 0;
  for (int i = (int)n - 1; i >= 0; i--) {
    for (u32 j = (u32)i + 1; j < n; j++) {
      int best = IMat[i * (int)n + (int)j];
      if (j > 0 && IMat[i * (int)n + (int)j - 1] > best) best = IMat[i * (int)n + (int)j - 1];
      if ((u32)i + 1 < n && IMat[(i + 1) * (int)n + (int)j] > best) best = IMat[(i + 1) * (int)n + (int)j];
      if (j > 0 && (u32)i + 1 < n) {
        int match = (seq[i] + seq[j] == 3) ? 1 : 0;
        int diag = IMat[(i + 1) * (int)n + (int)j - 1] + ((u32)i < j - 1 ? match : 0);
        if (diag > best) best = diag;
      }
      for (u32 k = (u32)i + 1; k < j; k++) {
        int s = IMat[i * (int)n + (int)k] + IMat[(k + 1) * n + j];
        if (s > best) best = s;
      }
      IMat[i * (int)n + (int)j] = best;
    }
  }
  for (u32 i = 0; i < n * n; i++) h = fnv_mix(h, (u32)IMat[i]);
#endif

  return h;
}

#ifdef NATIVE_CHECK
#include <stdio.h>
#include <stdlib.h>
int main(int argc, char **argv) {
  u32 n = argc > 1 ? (u32)strtoul(argv[1], 0, 10) : 48;
  printf("%u\n", benchmark(n));
  return 0;
}
#endif
