//go:build darwin && !ios && !sniptick_release

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

type pngProfileScenario struct {
	name           string
	pattern        int
	width          int
	height         int
	iterations     int
	withMarkupRect bool
}

var pngProfileScenarios = []pngProfileScenario{
	{name: "simple_1600x1000_srgb_1x", pattern: 0, width: 1600, height: 1000, iterations: 1},
	{name: "simple_1600x1000_srgb_5x", pattern: 0, width: 1600, height: 1000, iterations: 5},
	{name: "simple_1600x1000_p3_alpha_1x", pattern: 3, width: 1600, height: 1000, iterations: 1},
	{name: "simple_5856x3080_srgb_1x", pattern: 0, width: 5856, height: 3080, iterations: 1},
	{name: "nontrivial_5856x3080_p3_1x", pattern: 1, width: 5856, height: 3080, iterations: 1},
	{name: "high_entropy_5856x3080_srgb_1x", pattern: 2, width: 5856, height: 3080, iterations: 1},
	{name: "high_entropy_5856x3080_p3_alpha_1x", pattern: 4, width: 5856, height: 3080, iterations: 1},
	{name: "marked_5856x3080_srgb_1x", pattern: 0, width: 5856, height: 3080, iterations: 1, withMarkupRect: true},
	{name: "repeated_5x_high_entropy_5856x3080", pattern: 2, width: 5856, height: 3080, iterations: 5},
}

// TestPNGEncodeProfileSubprocess is invoked by TestPNGEncodeProfileSuite in a fresh
// process per scenario so proc_pid_rusage(RUSAGE_INFO_V4).ri_lifetime_max_phys_footprint
// reports the true, unpolluted lifetime peak physical footprint for that single scenario.
func TestPNGEncodeProfileSubprocess(t *testing.T) {
	if os.Getenv("SNIPTICK_PNG_PROFILE_SUBPROCESS") != "1" {
		t.Skip("subprocess helper; run TestPNGEncodeProfileSuite with SNIPTICK_PNG_PROFILE=1")
	}
	pattern, err := strconv.Atoi(os.Getenv("SNIPTICK_PNG_PATTERN"))
	if err != nil {
		t.Fatalf("invalid pattern: %v", err)
	}
	width, err := strconv.Atoi(os.Getenv("SNIPTICK_PNG_WIDTH"))
	if err != nil {
		t.Fatalf("invalid width: %v", err)
	}
	height, err := strconv.Atoi(os.Getenv("SNIPTICK_PNG_HEIGHT"))
	if err != nil {
		t.Fatalf("invalid height: %v", err)
	}
	iters, err := strconv.Atoi(os.Getenv("SNIPTICK_PNG_ITERS"))
	if err != nil {
		t.Fatalf("invalid iters: %v", err)
	}
	withMarkup := os.Getenv("SNIPTICK_PNG_MARKUP") == "1"

	res, ok := testBenchmarkPNGEncode(pattern, width, height, iters, withMarkup)
	if !ok {
		t.Fatal("SNPBenchmarkPNGEncode failed")
	}
	if !res.Verified {
		t.Fatal("ImageIO failed to decode benchmark PNG")
	}
	encoded, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("marshal result: %v", err)
	}
	fmt.Printf("PNG_PROFILE_JSON=%s\n", encoded)
}

func TestPNGEncodeProfileSuite(t *testing.T) {
	if os.Getenv("SNIPTICK_PNG_PROFILE") != "1" {
		t.Skip("set SNIPTICK_PNG_PROFILE=1 to run isolated-process PNG encode memory/latency profiling")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	const mib = 1024.0 * 1024.0
	t.Logf("%-36s %8s %8s %8s %8s %8s %8s %8s %9s",
		"scenario", "mean_ms", "min_ms", "pre_MiB", "peak_MiB", "dPk_MiB", "post_MiB", "mAll_MiB", "png_MiB")
	for _, sc := range pngProfileScenarios {
		cmd := exec.Command(exe, "-test.run=^TestPNGEncodeProfileSubprocess$", "-test.v")
		markup := "0"
		if sc.withMarkupRect {
			markup = "1"
		}
		cmd.Env = append(os.Environ(),
			"SNIPTICK_PNG_PROFILE_SUBPROCESS=1",
			"SNIPTICK_PNG_PATTERN="+strconv.Itoa(sc.pattern),
			"SNIPTICK_PNG_WIDTH="+strconv.Itoa(sc.width),
			"SNIPTICK_PNG_HEIGHT="+strconv.Itoa(sc.height),
			"SNIPTICK_PNG_ITERS="+strconv.Itoa(sc.iterations),
			"SNIPTICK_PNG_MARKUP="+markup,
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s subprocess failed: %v\n%s", sc.name, err, string(out))
		}
		var res pngEncodeBenchResult
		found := false
		for _, line := range strings.Split(string(out), "\n") {
			if payload, ok := strings.CutPrefix(line, "PNG_PROFILE_JSON="); ok {
				if err := json.Unmarshal([]byte(payload), &res); err != nil {
					t.Fatalf("%s unmarshal JSON: %v", sc.name, err)
				}
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("%s missing PNG_PROFILE_JSON in output:\n%s", sc.name, string(out))
		}
		meanMs := float64(res.TotalNanos) / float64(sc.iterations) / 1e6
		minMs := float64(res.MinIterNanos) / 1e6
		deltaPeak := 0.0
		if res.PeakPhysBytes > res.PrePhysBytes {
			deltaPeak = float64(res.PeakPhysBytes-res.PrePhysBytes) / mib
		}
		t.Logf("%-36s %8.2f %8.2f %8.2f %8.2f %8.2f %8.2f %8.2f %9.3f",
			sc.name,
			meanMs,
			minMs,
			float64(res.PrePhysBytes)/mib,
			float64(res.PeakPhysBytes)/mib,
			deltaPeak,
			float64(res.PostPhysBytes)/mib,
			float64(res.MallocAllocatedAfterBytes)/mib,
			float64(res.PNGBytes)/mib,
		)
	}
}

func BenchmarkFastPNGEncode(b *testing.B) {
	cases := []struct {
		name           string
		pattern        int
		width          int
		height         int
		withMarkupRect bool
	}{
		{"simple_1600x1000_srgb", 0, 1600, 1000, false},
		{"simple_1600x1000_p3_alpha", 3, 1600, 1000, false},
		{"simple_5856x3080_srgb", 0, 5856, 3080, false},
		{"nontrivial_5856x3080_p3", 1, 5856, 3080, false},
		{"high_entropy_5856x3080_srgb", 2, 5856, 3080, false},
		{"marked_5856x3080_srgb", 0, 5856, 3080, true},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			b.ResetTimer()
			res, ok := testBenchmarkPNGEncode(tc.pattern, tc.width, tc.height, b.N, tc.withMarkupRect)
			if !ok || !res.Verified {
				b.Fatalf("benchmark failed: ok=%t verified=%t", ok, res.Verified)
			}
			b.ReportMetric(float64(res.TotalNanos)/float64(b.N), "ns/op")
			b.ReportMetric(float64(res.PNGBytes)/(1024*1024), "png_MiB")
		})
	}
}
