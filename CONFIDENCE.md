# Holdout Confidence Score (`CONFIDENCE.md`)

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

Because the 150 public workloads and 150 `scorp` workloads have different average runtimes (the holdout suite is heavier on average), raw `S / P` ratios are not directly comparable to `1.0`. Instead, each runtime is normalized against its **execution class** (`compiler` vs. `interpreter`):

1. For each runtime on a given host, compute its steady-state geometric mean on the public workloads ($P$) and on the `scorp` holdout workloads ($S$), giving $r = S / P$.
2. Compute the **peer-class median** $M_{\text{class}}$ of $S / P$ across full-pass, non-tiered engines in the same execution class (`compiler` or `interpreter`).
3. Define the **peer-normalized holdout ratio**:

$$\text{peer\_ratio} = \frac{S / P}{M_{\text{class}}}, \qquad \text{peer\_deviance\_pct} = (\text{peer\_ratio} - 1) \times 100\%$$

- **`peer_ratio ≈ 1.0` (`0%`)**: Public and holdout performance scale in line with same-class peers.
- **`peer_ratio > 1.0` (positive deviance)**: The runtime is anomalously **faster on public than on unseen holdout** relative to peers — the primary signal of overfitting or benchmark gaming.
- **`peer_ratio < 1.0` (negative deviance)**: The runtime is actually faster on unseen holdout than on public relative to peers (common for tiered JITs that warm up more on heavier holdout workloads). This is **not** penalized as gaming.

---

## Score Calculation

Confidence is a **multiplicative product** of seven factors on a `0–100` scale, so any single strong anomaly acts as a veto:

$$\text{Confidence} = \operatorname{round}\!\left(100 \times p_{\text{peer}} \times p_{\text{cov}} \times p_{\text{shock}} \times p_{\text{compound}} \times p_{\text{lin}} \times p_{\text{base}} \times p_{\text{prec}},\; 1\right)$$

### 1. Asymmetric Peer-Class Generalization ($p_{\text{peer}}$)

Let $\ell = \ln(\text{peer\_ratio})$.

- **When public is faster than holdout relative to peers ($\ell > 0$):**
  A `4%` natural noise deadzone applies, followed by a steep linear + quadratic cliff:

  $$\text{exc} = \max(0,\; \ell - 0.04), \qquad p_{\text{peer}} = \exp\!\left(-7.5\,\text{exc} - 24.0\,\text{exc}^2\right)$$

  Flagged as `public-fast-vs-peers` when `peer_ratio > 1.10` (`+10%`).

- **When holdout is faster than public relative to peers ($\ell \le 0$):**
  Gentle floor only (no gaming penalty):

  $$\text{neg} = \max(0,\; -\ell - 0.25), \qquad p_{\text{peer}} = \exp\!\left(-0.15\,\text{neg}\right)$$

### 2. Coverage Asymmetry & Holdout Failures ($p_{\text{cov}}$)

Let $\text{pub\_pass\_rate}$ and $\text{scorp\_pass\_rate}$ be the fractions of passed workloads in each suite:

$$\text{cov\_gap} = \max(0,\; \text{pub\_pass\_rate} - \text{scorp\_pass\_rate}), \qquad \text{scorp\_fail\_rate} = \max(0,\; 1 - \text{scorp\_pass\_rate})$$

$$p_{\text{cov}} = \exp\!\left(-4.5 \cdot \text{scorp\_fail\_rate}\right) \times \exp\!\left(-14.0 \cdot \text{cov\_gap}\right)$$

Passing public workloads while failing unseen holdout workloads is penalized steeply (`scorp-coverage-gap` above `2.5%`, or `scorp-failures` above `2%`).

### 3. Release-over-Release Self-Drift & Uncanny Jumps ($p_{\text{shock}}$)

Across an engine's recorded release history on the same host, let $\text{prior}$ be the sequence of previous distinct releases' `peer_ratio` values:

$$\text{rel\_self\_drift} = \frac{\text{peer\_ratio}}{\operatorname{median}(\text{prior})}, \qquad \text{rel\_last\_step} = \frac{\text{peer\_ratio}}{\text{prior}[-1]}$$

To prevent false positives from single-release mean reversion when $n_{\text{versions}} \ge 4$:

$$\text{eff\_last} = \begin{cases} \min\!\left(\ln(\text{rel\_last\_step}),\; \max(0,\; \ln(\text{rel\_self\_drift}) + 0.03)\right) & \text{if } n_{\text{versions}} \ge 4 \\ \ln(\text{rel\_last\_step}) & \text{otherwise} \end{cases}$$

Then with a `5%` deadzone:

$$\text{drift} = \max\!\left(\ln(\text{rel\_self\_drift}),\; 0.90 \cdot \text{eff\_last}\right), \qquad \text{exc}_d = \max(0,\; \text{drift} - 0.05)$$

$$p_{\text{shock}} = \exp\!\left(-6.5\,\text{exc}_d - 18.0\,\text{exc}_d^2\right)$$

Flagged as `uncanny-self-drift` or `uncanny-release-jump` above `+12%`.

### 4. Compounding Multi-Signal Veto ($p_{\text{compound}}$)

If an engine is simultaneously anomalously fast on public (`peer_ratio > 1.10`) **and** shows either a holdout coverage gap (`cov_gap > 2.5%`) or an uncanny release jump (`rel_self_drift > 1.10` or `eff_last > ln(1.10)`):

$$p_{\text{compound}} = 0.60 \quad (\text{flagged as }\texttt{multi-signal-gaming-risk}), \qquad \text{otherwise } 1.0$$

### 5. Lineage, Baseline Integrity & Measurement Precision ($p_{\text{lin}} \times p_{\text{base}} \times p_{\text{prec}}$)

- **Lineage ($p_{\text{lin}}$):** `1.0` when the engine has $\ge 2$ recorded releases with `scorp` history; `0.94` for a first-time single snapshot.
- **Baseline integrity ($p_{\text{base}}$):** `1.0` when the public corpus and `calls/wasm-to-host` contract SHA-256 match the expected manifest; `0.92` otherwise.
- **Measurement precision ($p_{\text{prec}}$):**

  $$p_{\text{prec}} = \operatorname{clamp}\!\left(1.0 - \frac{\max(0,\; \text{mean\_rel\_ci} - 0.02)}{0.25},\; 0.80,\; 1.0\right)$$

  No penalty when average 95% CI half-width is $\le \pm 2\%$; mild linear decay up to a `0.80` floor for noisier runs.

---

## Confidence Tiers

Tiers require **both** the aggregate score and hard per-signal gates to pass:

| Tier | Score | Peer Deviance | Coverage Gap | Self-Drift / Jump | Meaning |
|---|---:|---:|---:|---:|---|
| **`high`** | $\ge 85.0$ | $\le +9.0\%$ | $\le 1.0\%$ | $\le +10.0\%$ | Public performance & correctness generalize cleanly to unseen holdout workloads |
| **`moderate`** | $\ge 65.0$ | $\le +12.0\%$ | $\le 2.5\%$ | $\le +14.0\%$ | Minor divergence or holdout failures; worth noting alongside rankings |
| **`investigate`** | $< 65.0$ | $> +12.0\%$ | $> 2.5\%$ | $> +14.0\%$ | Material public-vs-holdout divergence, coverage gap, or sudden jump — inspect before trusting public-only rankings |

---

## See Also

- [GOVERNANCE.md](GOVERNANCE.md) — Conflict-of-interest disclosure, bias mitigations (`ocorp` + `scorp`), and execution safety rules.
- [README.md](README.md) — Overview, CLI usage, and corpus verification.
