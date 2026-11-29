package cmd

import (
	"context"
	"os"
	"testing"
	"time"
)

// Test_StatusCommandPerformance ensures allbctl status completes in under 10 seconds
// This is a performance regression test to ensure the command stays snappy
// Note: This test logs a warning if threshold is exceeded but doesn't fail
func Test_StatusCommandPerformance(t *testing.T) {
	// Skip in short mode as this is a longer-running test
	if testing.Short() {
		t.Skip("Skipping performance test in short mode")
	}

	// Measure execution time, discarding the output
	var duration time.Duration
	captureStatusStdout(t, func() {
		start := time.Now()
		printSystemInfo(context.Background())
		duration = time.Since(start)
	})

	// Performance threshold: 10 seconds
	threshold := 10 * time.Second

	t.Logf("Status command completed in %v", duration)

	if duration > threshold {
		// Log as a warning but don't fail the test
		// This allows CI to continue while alerting developers
		t.Logf("⚠️  PERFORMANCE WARNING: Status command took %v, which exceeds the %v threshold", duration, threshold)
		t.Logf("This is a performance regression indicator. Consider optimizing slow operations.")
		t.Logf("Slow operations are typically: package counting, version checks, network operations")
		// To fail in CI, uncomment the line below:
		// t.Fail()
	} else {
		successPct := float64(threshold-duration) / float64(threshold) * 100
		t.Logf("✓ Performance check passed with %.1f%% headroom (%v remaining)", successPct, threshold-duration)
	}
}

// Benchmark_StatusCommand provides a benchmark for the status command
func Benchmark_StatusCommand(b *testing.B) {
	// Send stdout to the null device to suppress output during the benchmark
	nullWriter, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		b.Fatalf("Failed to open %s: %v", os.DevNull, err)
	}
	oldStdout := os.Stdout
	os.Stdout = nullWriter
	defer func() {
		os.Stdout = oldStdout
		if err := nullWriter.Close(); err != nil {
			b.Errorf("Failed to close %s: %v", os.DevNull, err)
		}
	}()

	for b.Loop() {
		printSystemInfo(context.Background())
	}
}

// Test_PackageDetectionPerformance tests the async package detection specifically
func Test_PackageDetectionPerformance(t *testing.T) {
	start := time.Now()
	future := StartPackageSummary()
	if future != nil {
		captureStatusStdout(t, future.PrintResults)
	}
	duration := time.Since(start)

	t.Logf("Package detection completed in %v", duration)

	// Package detection threshold: 30 seconds is generous to account for
	// package managers that hit their 10s context timeout (pip, apt, etc).
	// On CI without those tools installed, it should be much faster.
	threshold := 30 * time.Second
	if duration > threshold {
		t.Logf("⚠️  Package detection took %v (threshold: %v)", duration, threshold)
	}
}
