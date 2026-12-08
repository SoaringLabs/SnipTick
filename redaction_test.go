package main

import (
	"bufio"
	"context"
	"errors"
	"io"
	"math"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"
)

func extractUTF16Slice(s string, sp sensitiveSpan) string {
	units := utf16.Encode([]rune(s))
	if sp.UTF16Start < 0 || sp.UTF16Start+sp.UTF16Len > len(units) {
		return "<out-of-bounds>"
	}
	return string(utf16.Decode(units[sp.UTF16Start : sp.UTF16Start+sp.UTF16Len]))
}

func TestFindSensitiveTextSpansPatternsAndUTF16Offsets(t *testing.T) {
	tests := []struct {
		name      string
		line      string
		wantTexts []string
	}{
		{
			name:      "email with Chinese prefix",
			line:      "绑定邮箱：lin.chen+work@demo.example (已验证)",
			wantTexts: []string{"lin.chen+work@demo.example"},
		},
		{
			name:      "emoji surrogate pair preserves exact UTF-16 range",
			line:      "🔒 联系 138 0013 8042 或 alex@example.test",
			wantTexts: []string{"138 0013 8042", "alex@example.test"},
		},
		{
			name:      "IPv4 and IPv6 addresses",
			line:      "最近登录 10.24.8.19 / 2001:db8::1",
			wantTexts: []string{"10.24.8.19", "2001:db8::1"},
		},
		{
			name:      "rejects version numbers, invalid IPs, dates and timestamps",
			line:      "Build v1.2.3.4 at 12:34:56 on 2026-12-08 (999.1.2.3, 1.2.3.4.5)",
			wantTexts: nil,
		},
		{
			name:      "international and US phone numbers",
			line:      "Call +86 139-1234-5678 or (415) 555-0199",
			wantTexts: []string{"+86 139-1234-5678", "(415) 555-0199"},
		},
		{
			name:      "Chinese landline",
			line:      "客服电话 010-82345678",
			wantTexts: []string{"010-82345678"},
		},
		{
			name:      "valid Chinese 18-digit Resident ID (MOD 11-2 checksum)",
			line:      "身份证 11010519491231002X 已核验",
			wantTexts: []string{"11010519491231002X"},
		},
		{
			name:      "rejects invalid Chinese ID checksum",
			line:      "订单号 110105194912310021",
			wantTexts: nil,
		},
		{
			name:      "valid Luhn Visa card number",
			line:      "卡号 4532 0151 1283 0366",
			wantTexts: []string{"4532 0151 1283 0366"},
		},
		{
			name:      "rejects invalid Luhn card number",
			line:      "卡号 4532 0151 1283 0367",
			wantTexts: nil,
		},
		{
			name:      "prefixed API key and Bearer token",
			line:      "Authorization: Bearer abcdef1234567890ABCDEF123456 and sk-proj-1234567890abcdef123456",
			wantTexts: []string{"abcdef1234567890ABCDEF123456", "sk-proj-1234567890abcdef123456"},
		},
		{
			name:      "routine public UI labels are untouched",
			line:      "Account Settings · Production · Workspace ID: ws-9041 · Version 4.21",
			wantTexts: nil,
		},
		{
			name:      "unambiguous credential label keeps its text visible",
			line:      "登录密码：DEMO-ONLY-417!",
			wantTexts: []string{"DEMO-ONLY-417!"},
		},
		{
			name:      "ordinary date is preserved",
			line:      "到期日：12/2099",
			wantTexts: nil,
		},
		{
			name:      "card context distinguishes expiry from an ordinary date",
			line:      "卡片到期日：12/2099",
			wantTexts: []string{"12/2099"},
		},
		{
			name:      "OCR full width punctuation in a labelled phone value",
			line:      "电话号码：+1（202） 555‑0142",
			wantTexts: []string{"+1（202） 555‑0142"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			spans := findSensitiveTextSpans(tc.line)
			if len(spans) != len(tc.wantTexts) {
				var got []string
				for _, sp := range spans {
					got = append(got, extractUTF16Slice(tc.line, sp))
				}
				t.Fatalf("findSensitiveTextSpans(%q) = %q (%+v), want %q", tc.line, got, spans, tc.wantTexts)
			}
			for i, sp := range spans {
				got := extractUTF16Slice(tc.line, sp)
				if got != tc.wantTexts[i] {
					t.Errorf("span[%d] = %q, want %q", i, got, tc.wantTexts[i])
				}
			}
		})
	}
}

func TestAIBoxCoordinateConversion(t *testing.T) {
	ai, ok := normalizedRectFromAIBox([]int{150, 250, 600, 350})
	if !ok || math.Abs(ai.Left-0.15) > 1e-9 || math.Abs(ai.Top-0.25) > 1e-9 ||
		math.Abs(ai.Right-0.60) > 1e-9 || math.Abs(ai.Bottom-0.35) > 1e-9 {
		t.Fatalf("AI box conversion = %+v, ok=%v", ai, ok)
	}
	if _, ok := normalizedRectFromAIBox([]int{500, 200, 400, 300}); ok {
		t.Fatal("inverted AI box must be rejected")
	}
}

func TestCloudRedactionDropsOrdinaryFieldsAndWholeColumns(t *testing.T) {
	const reply = `{"regions":[
		{"label":"direct_contact","box":[320,180,500,205]},
		{"label":"payment","box":[320,225,440,250]},
		{"label":"company","box":[320,270,470,295]},
		{"label":"username","box":[320,315,450,340]},
		{"label":"credential","box":[300,150,730,840]}
	]}`
	got, err := parseAIDetection(reply)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Regions) != 2 || got.Regions[0].Label != "direct_contact" || got.Regions[1].Label != "payment" {
		t.Fatalf("expected only the specific contact and payment values, got %+v", got.Regions)
	}
}

func TestCompactCodexRedactionValidation(t *testing.T) {
	got, err := parseAICompactDetection(`{"regions":[[4,320,180,500,205],[3,320,225,440,250],[1,300,150,730,840],[4,320,180,500,205]]}`)
	if err != nil || len(got.Regions) != 2 || got.Regions[0].Label != "direct_contact" || got.Regions[1].Label != "payment" {
		t.Fatalf("compact detections = %+v, %v", got, err)
	}
	for _, response := range []string{
		`{"regions":[[9,320,180,500,205]]}`,
		`{"regions":[[4,320,180,500]]}`,
		`{"regions":[[4,320,180,1001,205]]}`,
	} {
		if _, err := parseAICompactDetection(response); !errors.Is(err, errAIOutput) {
			t.Errorf("invalid compact response accepted: %s", response)
		}
	}
}

type redactionTestPipe struct{ io.Writer }

func (redactionTestPipe) Close() error { return nil }

func TestCodexRedactionChecksTheSelectedAccount(t *testing.T) {
	backend := aiCodexBackend{email: "selected@example.test"}
	for _, tc := range []struct {
		email string
		want  error
	}{
		{"SELECTED@example.test", nil},
		{"different@example.test", errAIAuth},
	} {
		var request strings.Builder
		rpc := &aiCodexRPC{
			in:      redactionTestPipe{&request},
			scanner: bufio.NewScanner(strings.NewReader(`{"id":1,"result":{"account":{"type":"chatgpt","email":"` + tc.email + `"}}}`)),
		}
		if err := backend.checkAccount(rpc); !errors.Is(err, tc.want) {
			t.Fatalf("account check returned %v, want %v", err, tc.want)
		}
		if !strings.Contains(request.String(), `"method":"account/read"`) || !strings.Contains(request.String(), `"refreshToken":false`) {
			t.Fatalf("unexpected account check request: %s", request.String())
		}
	}
}

func TestCodexRedactionCancelsPendingPreparation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	process, stopProcess := context.WithCancel(context.Background())
	defer stopProcess()
	prepared := &aiCodexPreparation{ctx: process, cancel: stopProcess, opened: make(chan aiCodexPreparedConnection)}
	cancel()
	if _, _, err := prepared.detect(ctx, aiModel{}, nil); !errors.Is(err, context.Canceled) || process.Err() == nil {
		t.Fatalf("detect returned %v, process context reports %v", err, process.Err())
	}
}

func TestFilterAndSplitCandidatesDeduplicatesPreservesUnmaskedAndRespectsManualPriority(t *testing.T) {
	t.Run("preserves intact small detections", func(t *testing.T) {
		bounds, ok := normalizedRectFromAIBox([]int{100, 100, 114, 111})
		if !ok {
			t.Fatal("expected valid small detection")
		}
		candidate := redactionCandidate{Bounds: bounds, Origin: redactionOriginCloud}
		unrelated := redactionCandidate{Bounds: normalizedRect{0.50, 0.50, 0.60, 0.60}, Origin: redactionOriginManual}
		got := filterAndSplitCandidates([]redactionCandidate{candidate}, []redactionCandidate{unrelated}, nil, false)
		if len(got) != 1 || got[0] != candidate {
			t.Fatalf("expected intact small detection %+v, got %+v", candidate, got)
		}
	})

	t.Run("jittery duplicate across local and cloud is dropped", func(t *testing.T) {
		existing := []redactionCandidate{
			{Bounds: normalizedRect{0.20, 0.30, 0.50, 0.35}, Origin: redactionOriginLocal},
		}
		incoming := []redactionCandidate{
			{Bounds: normalizedRect{0.195, 0.295, 0.505, 0.355}, Origin: redactionOriginCloud},
		}
		got := filterAndSplitCandidates(incoming, existing, nil, false)
		if len(got) != 0 {
			t.Fatalf("expected padded duplicate to be dropped, got %+v", got)
		}
	})

	t.Run("partial overlap preserves unmasked sensitive portion without overriding manual", func(t *testing.T) {
		existing := []redactionCandidate{
			{Bounds: normalizedRect{0.45, 0.40, 0.60, 0.45}, Origin: redactionOriginManual},
		}
		incoming := []redactionCandidate{
			{Bounds: normalizedRect{0.20, 0.40, 0.60, 0.45}, Origin: redactionOriginCloud, Label: "contract"},
		}
		got := filterAndSplitCandidates(incoming, existing, nil, false)
		if len(got) != 1 {
			t.Fatalf("expected 1 uncovered remainder piece, got %+v", got)
		}
		want := normalizedRect{0.20, 0.40, 0.45, 0.45}
		if math.Abs(got[0].Bounds.Left-want.Left) > 1e-9 ||
			math.Abs(got[0].Bounds.Right-want.Right) > 1e-9 ||
			math.Abs(got[0].Bounds.Top-want.Top) > 1e-9 ||
			math.Abs(got[0].Bounds.Bottom-want.Bottom) > 1e-9 {
			t.Fatalf("remainder bounds = %+v, want %+v", got[0].Bounds, want)
		}
	})

	t.Run("manual mask covering most of a suggestion still lets the suggestion cover the rest", func(t *testing.T) {
		existing := []redactionCandidate{
			{Bounds: normalizedRect{0.2, 0.4, 0.52, 0.45}, Origin: redactionOriginManual},
		}
		incoming := []redactionCandidate{
			{Bounds: normalizedRect{0.2, 0.4, 0.6, 0.45}, Origin: redactionOriginCloud},
		}
		got := filterAndSplitCandidates(incoming, existing, nil, false)
		want := normalizedRect{0.52, 0.4, 0.6, 0.45}
		if len(got) != 1 || got[0].Bounds != want {
			t.Fatalf("expected uncovered remainder %+v, got %+v", want, got)
		}
	})

	t.Run("suppressed deleted or moved region does not reappear from late source", func(t *testing.T) {
		suppressed := []normalizedRect{{0.70, 0.85, 0.85, 0.90}}
		incoming := []redactionCandidate{
			{Bounds: normalizedRect{0.695, 0.845, 0.855, 0.905}, Origin: redactionOriginCloud},
			{Bounds: normalizedRect{0.10, 0.10, 0.30, 0.15}, Origin: redactionOriginCloud},
		}
		got := filterAndSplitCandidates(incoming, nil, suppressed, false)
		if len(got) != 1 || got[0].Bounds.Left != 0.10 {
			t.Fatalf("expected only non-suppressed candidate, got %+v", got)
		}
	})

	t.Run("clear auto suppresses late arrivals until undone", func(t *testing.T) {
		incoming := []redactionCandidate{
			{Bounds: normalizedRect{0.10, 0.10, 0.30, 0.15}, Origin: redactionOriginCloud},
		}
		if got := filterAndSplitCandidates(incoming, nil, nil, true); len(got) != 0 {
			t.Fatalf("expected all late auto candidates suppressed after Clear Auto, got %+v", got)
		}
	})
}

func TestRedactionCoordinatorRunsLocalAndCloudConcurrentlyAndGuardsSession(t *testing.T) {
	coord := &redactionCoordinator{}

	localStarted := make(chan struct{})
	cloudStarted := make(chan struct{})
	releaseLocal := make(chan struct{})
	releaseCloud := make(chan struct{})

	var mu sync.Mutex
	var published []redactionSourceResult
	done := make(chan redactionSourceResult, 4)

	startedCloud := coord.start(
		1,
		func(ctx context.Context) ([]redactionCandidate, error) {
			close(localStarted)
			<-releaseLocal
			return []redactionCandidate{{Bounds: normalizedRect{0.1, 0.1, 0.3, 0.2}, Origin: redactionOriginLocal}}, nil
		},
		func(ctx context.Context) ([]redactionCandidate, error) {
			close(cloudStarted)
			<-releaseCloud
			return []redactionCandidate{{Bounds: normalizedRect{0.4, 0.4, 0.7, 0.5}, Origin: redactionOriginCloud}}, nil
		},
		func(res redactionSourceResult) {
			mu.Lock()
			published = append(published, res)
			mu.Unlock()
			done <- res
		},
	)
	if !startedCloud {
		t.Fatal("expected cloud branch to be marked started")
	}

	// Both local and cloud MUST start independently without waiting for each other.
	select {
	case <-localStarted:
	case <-time.After(time.Second):
		t.Fatal("local scan did not start immediately")
	}
	select {
	case <-cloudStarted:
	case <-time.After(time.Second):
		t.Fatal("cloud scan waited serially on local scan instead of starting concurrently")
	}

	// Release cloud first to prove out-of-order independent publication works.
	close(releaseCloud)
	first := <-done
	if first.Source != redactionScanSourceCloud || len(first.Regions) != 1 {
		t.Fatalf("first result = %+v, want cloud result", first)
	}

	// Cancel session (simulating user confirming or canceling before local returns).
	coord.cancel(1)
	close(releaseLocal)
	time.Sleep(40 * time.Millisecond)

	mu.Lock()
	count := len(published)
	mu.Unlock()
	if count != 1 {
		t.Fatalf("late local result after cancel should be ignored, published=%d", count)
	}
}

func TestRedactionCoordinatorDropsStaleSessionOnNewCaptureAndReportsCloudError(t *testing.T) {
	coord := &redactionCoordinator{}

	s1Canceled := make(chan struct{})
	s2Done := make(chan redactionSourceResult, 2)

	coord.start(
		10,
		func(ctx context.Context) ([]redactionCandidate, error) {
			<-ctx.Done()
			close(s1Canceled)
			return []redactionCandidate{{Bounds: normalizedRect{0.1, 0.1, 0.2, 0.2}, Origin: redactionOriginLocal}}, nil
		},
		nil,
		func(res redactionSourceResult) {
			t.Errorf("stale session 10 published unexpected result: %+v", res)
		},
	)

	// Starting session 11 must cancel session 10 immediately.
	coord.start(
		11,
		func(ctx context.Context) ([]redactionCandidate, error) {
			return []redactionCandidate{{Bounds: normalizedRect{0.2, 0.2, 0.4, 0.3}, Origin: redactionOriginLocal}}, nil
		},
		func(ctx context.Context) ([]redactionCandidate, error) {
			return nil, errors.New("network timeout")
		},
		func(res redactionSourceResult) {
			s2Done <- res
		},
	)

	select {
	case <-s1Canceled:
	case <-time.After(time.Second):
		t.Fatal("starting new capture session did not cancel previous session")
	}

	var gotLocal, gotCloudErr bool
	for i := 0; i < 2; i++ {
		res := <-s2Done
		if res.SessionID != 11 {
			t.Fatalf("unexpected session id %d", res.SessionID)
		}
		if res.Source == redactionScanSourceLocal && res.Err == nil && len(res.Regions) == 1 {
			gotLocal = true
		}
		if res.Source == redactionScanSourceCloud && res.Err != nil {
			gotCloudErr = true
		}
	}
	if !gotLocal || !gotCloudErr {
		t.Fatalf("expected both local success and explicit cloud error, gotLocal=%v gotCloudErr=%v", gotLocal, gotCloudErr)
	}
}
