package runner

import "testing"

func TestIterConverged(t *testing.T) {
	// Fewer than 3 samples never converges.
	if iterConverged([]float64{100, 100}, 0.05, true) {
		t.Fatal("expected <3 samples not to converge")
	}
	// Tight cluster within <5% converges.
	if !iterConverged([]float64{100, 101, 102}, 0.05, true) {
		t.Fatal("expected tight <5% cluster to converge")
	}
	// Wide spread >5% does not converge.
	if iterConverged([]float64{100, 110, 120}, 0.05, true) {
		t.Fatal("expected wide >5% spread not to converge")
	}
	// Tight cluster with one extreme warmup/GC outlier converges when trimOutliers=true.
	if !iterConverged([]float64{500, 100, 101, 100.5, 101.2}, 0.05, true) {
		t.Fatal("expected tight cluster with 1 extreme outlier to converge when trimOutliers=true")
	}
	// Same data without outlier trimming does not converge.
	if iterConverged([]float64{500, 100, 101, 100.5, 101.2}, 0.05, false) {
		t.Fatal("expected outlier to prevent convergence when trimOutliers=false")
	}
}
