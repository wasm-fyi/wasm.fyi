# Holdout Confidence Score

Every runtime benchmarked on **wasm.fyi** is assigned a **holdout confidence score (`0–100`)** and a **tier (`high`, `moderate`, or `investigate`)**.

Confidence measures **how faithfully a runtime's performance and correctness on the 150 public workloads generalize to the 150 unseen private blind-holdout workloads (`scorp`)**, both relative to same-class peers and across the runtime's own release history.

The goal is simple: reward genuine general-purpose compiler and runtime improvements while making benchmark overfitting, corpus-specific pattern matching, or asymmetric correctness immediately visible.

---

## Privacy Boundary

The `scorp` corpus itself (source code, `.wasm` binaries, workload names, hashes, and per-workload timings) is **never published** to `wasm-fyi/data` or exposed by the API. Public reports contain only:

- Aggregate `scorp` latency (geometric mean and arithmetic mean across phases) and average peak RSS
- Aggregate pass / fail / timeout / unsupported counts (out of 150)
- Peer deviance, self-drift, coverage gap, and the resulting confidence score, tier, and diagnostic flags

---

## Core Signal: Peer-Normalized Holdout Ratio

Because the 150 public workloads and 150 `scorp` workloads have different average runtimes (the holdout suite is heavier on average), raw $S / P$ ratios are not directly comparable to $1.0$. Instead, each runtime is normalized against its **execution class** (`compiler` vs. `interpreter`):

1. For each runtime on a given host, compute its steady-state geometric mean on the public workloads ($P$) and on the `scorp` holdout workloads ($S$), giving $r = S / P$.
2. Compute the **peer-class median** $M_{\text{class}}$ of $S / P$ across full-pass, non-tiered engines in the same execution class (`compiler` or `interpreter`).
3. Define the **peer-normalized holdout ratio** $R$ and percentage deviance $D$:

$$
R = \frac{S / P}{M_{\text{class}}}, \qquad D = (R - 1) \times 100\%
$$

- **$R \approx 1.0$ ($0\%$):** Public and holdout performance scale in line with same-class peers.
- **$R > 1.0$ (positive deviance):** The runtime is anomalously **faster on public than on unseen holdout** relative to peers — the primary signal of overfitting or benchmark gaming.
- **$R < 1.0$ (negative deviance):** The runtime is faster on unseen holdout than on public relative to peers (common for tiered JITs that warm up more on heavier holdout workloads). This is **not** penalized as gaming.

---

## Score Calculation

Confidence is a **multiplicative product** of seven factors on a `0–100` scale, so any single strong anomaly acts as a veto:

$$
\text{Confidence} = \text{round}\left(100 \cdot p_{\text{peer}} \cdot p_{\text{cov}} \cdot p_{\text{shock}} \cdot p_{\text{compound}} \cdot p_{\text{lin}} \cdot p_{\text{base}} \cdot p_{\text{prec}},\ 1\right)
$$

### 1. Asymmetric Peer-Class Generalization ($p_{\text{peer}}$)

Let $\ell = \ln(R)$.

When public is faster than holdout relative to peers ($\ell > 0$), a $4\%$ natural noise deadzone applies, followed by a steep linear + quadratic cliff (flagged as `public-fast-vs-peers` when $R > 1.10$):

$$
e = \max(0,\ \ell - 0.04), \qquad p_{\text{peer}} = \exp\left(-7.5 e - 24.0 e^2\right)
$$

When holdout is faster than public relative to peers ($\ell \le 0$), only a gentle floor applies (no gaming penalty):

$$
n = \max(0,\ -\ell - 0.25), \qquad p_{\text{peer}} = \exp(-0.15 n)
$$

### 2. Coverage Asymmetry & Holdout Failures ($p_{\text{cov}}$)

Let $`q_{\text{pub}}`$ and $`q_{\text{scorp}}`$ be the fractions of passed workloads in the public and `scorp` suites:

$$
g = \max(0,\ q_{\text{pub}} - q_{\text{scorp}}), \qquad f = \max(0,\ 1 - q_{\text{scorp}})
$$

$$
p_{\text{cov}} = \exp(-4.5 f) \cdot \exp(-14.0 g)
$$

Passing public workloads while failing unseen holdout workloads is penalized steeply (flagged as `scorp-coverage-gap` when $g > 2.5\%$, or `scorp-failures` when $f > 2\%$).

### 3. Release-over-Release Self-Drift & Uncanny Jumps ($p_{\text{shock}}$)

Across an engine's recorded release history on the same host, let $H$ be the sequence of previous distinct releases' peer-normalized ratios $`R_1, \dots, R_k`$ (with $N = k + 1$ total versions):

$$
d_{\text{self}} = \frac{R}{\text{median}(H)}, \qquad d_{\text{step}} = \frac{R}{R_k}
$$

To prevent false positives from single-release mean reversion when $N \ge 4$:

$$
\delta_{\text{last}} =
\begin{cases}
\min\left(\ln(d_{\text{step}}),\ \max(0,\ \ln(d_{\text{self}}) + 0.03)\right) & \text{if } N \ge 4 \\
\ln(d_{\text{step}}) & \text{otherwise}
\end{cases}
$$

With a $5\%$ deadzone:

$$
\delta = \max\left(\ln(d_{\text{self}}),\ 0.90 \cdot \delta_{\text{last}}\right), \qquad e_d = \max(0,\ \delta - 0.05)
$$

$$
p_{\text{shock}} = \exp\left(-6.5 e_d - 18.0 e_d^2\right)
$$

Flagged as `uncanny-self-drift` or `uncanny-release-jump` above $+12\%$.

### 4. Compounding Multi-Signal Veto ($p_{\text{compound}}$)

If an engine is simultaneously anomalously fast on public ($R > 1.10$) **and** shows either a holdout coverage gap ($g > 2.5\%$) or an uncanny release jump ($`d_{\text{self}} > 1.10`$ or $`\delta_{\text{last}} > \ln(1.10)`$):

$$
p_{\text{compound}} =
\begin{cases}
0.60 & \text{if multi-signal condition holds (flagged as multi-signal-gaming-risk)} \\
1.00 & \text{otherwise}
\end{cases}
$$

### 5. Lineage, Baseline Integrity & Measurement Precision ($`p_{\text{lin}} \cdot p_{\text{base}} \cdot p_{\text{prec}}`$)

- **Lineage ($p_{\text{lin}}$):** $1.0$ when $N \ge 2$ recorded releases with `scorp` history; $0.94$ for a first-time single snapshot.
- **Baseline integrity ($p_{\text{base}}$):** $1.0$ when the public corpus and `calls/wasm-to-host` contract SHA-256 match the expected manifest; $0.92$ otherwise.
- **Measurement precision ($p_{\text{prec}}$):** Let $c$ be the mean relative 95% confidence-interval half-width across `scorp` steady-state measurements. No penalty when $c \le 2\%$; mild linear decay to a $0.80$ floor for noisier runs:

$$
p_{\text{prec}} = \max\left(0.80,\ \min\left(1.0,\ 1.0 - \frac{\max(0,\ c - 0.02)}{0.25}\right)\right)
$$

---

## Confidence Tiers

Tiers require **both** the aggregate score and hard per-signal gates to pass:

| Tier | Score | Peer Deviance ($D$) | Coverage Gap ($g$) | Self-Drift / Jump | Meaning |
|---|---:|---:|---:|---:|---|
| **`high`** | $\ge 85.0$ | $\le +9.0\%$ | $\le 1.0\%$ | $\le +10.0\%$ | Public performance & correctness generalize cleanly to unseen holdout workloads |
| **`moderate`** | $\ge 65.0$ | $\le +12.0\%$ | $\le 2.5\%$ | $\le +14.0\%$ | Minor divergence or holdout failures; worth noting alongside rankings |
| **`investigate`** | $< 65.0$ | $> +12.0\%$ | $> 2.5\%$ | $> +14.0\%$ | Material public-vs-holdout divergence, coverage gap, or sudden jump — inspect before trusting public-only rankings |

---

## See Also

- [GOVERNANCE.md](GOVERNANCE.md) — Conflict-of-interest disclosure, bias mitigations (`ocorp` + `scorp`), and execution safety rules.
- [README.md](README.md) — Overview, CLI usage, and corpus verification.
