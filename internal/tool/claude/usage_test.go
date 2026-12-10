package claude

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
)

type usageTransport func(*http.Request) (*http.Response, error)

func (f usageTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestUsageReadsOnlyTheQuotaEndpointAndRecognizesRealZero(t *testing.T) {
	client := usageClient()
	calls := 0
	client.Transport = usageTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != http.MethodGet || r.URL.String() != usageEndpoint || r.Body != nil || r.Header.Get("Authorization") != "Bearer fixture-secret" || r.Header.Get("anthropic-beta") != "oauth-2025-04-20" {
			t.Fatal("quota request changed endpoint, method or authentication")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"five_hour":{"utilization":0,"resets_at":"2026-11-15T14:00:00Z"},"seven_day":{"utilization":3.5,"resets_at":"2026-11-22T04:00:00Z"}}`)), Header: make(http.Header)}, nil
	})
	p := fetchUsage(t.Context(), client, "fixture-secret", "")
	if calls != 1 || p.Status != tool.ProbeOK || !p.UsageReported || len(p.Windows) != 2 || p.Windows[0].Percent != 0 || p.Windows[1].Percent != 3.5 || p.Windows[1].ResetsAt.IsZero() {
		t.Fatalf("unexpected quota observation: %+v", p)
	}
}

func TestUsageFailuresNeverPublishResponseTextOrFollowRedirects(t *testing.T) {
	for _, status := range []int{301, 401, 403, 429, 500} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			client := usageClient()
			calls := 0
			client.Transport = usageTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				return &http.Response{StatusCode: status, Header: http.Header{"Location": {"https://example.net/secret"}}, Body: io.NopCloser(strings.NewReader("fixture-secret provider body")), Request: r}, nil
			})
			p := fetchUsage(t.Context(), client, "fixture-secret", "")
			if calls != 1 || p.Status != tool.ProbeError || p.UsageReported || p.Windows != nil || p.UsageError == "" || strings.Contains(p.Detail+p.UsageError, "fixture-secret") {
				t.Fatalf("unsafe failure: %+v, requests=%d", p, calls)
			}
		})
	}
	client := usageClient()
	client.Transport = usageTransport(func(r *http.Request) (*http.Response, error) {
		return nil, errors.New("fixture-secret transport detail")
	})
	if p := fetchUsage(t.Context(), client, "fixture-secret", ""); strings.Contains(p.Detail, "fixture-secret") || p.UsageReported {
		t.Fatal("transport details leaked or a failed request became an observation")
	}
}

func TestUsageParsingDoesNotInventMissingOrInvalidPercentages(t *testing.T) {
	for _, body := range []string{`{}`, `null`, `[]`, `{"error":"denied"}`, `{"five_hour":{}}`, `{"five_hour":{"utilization":null}}`, `{"five_hour":{"utilization":"0"}}`, `{"five_hour":{"utilization":true}}`, `{"five_hour":{"utilization":-1}}`, `{"five_hour":{"utilization":20,"resets_at":"bad-date"}}`, `{"five_hour":{"utilization":20}} trailing`} {
		if windows, ok := parseUsage([]byte(body)); ok || windows != nil {
			t.Errorf("invalid response accepted: %s", body)
		}
	}
	if windows, ok := parseUsage([]byte(`{"five_hour":null,"seven_day":null}`)); !ok || len(windows) != 0 {
		t.Fatal("explicit absence should replace the old quota without inventing zero")
	}
	if windows, ok := parseUsage([]byte(`{"seven_day":null,"seven_day_oauth_apps":{"utilization":12},"seven_day_sonnet":{"utilization":7}}`)); !ok || len(windows) != 2 || windows[0].Label != "7d" || windows[1].Label != "Sonnet 7d" {
		t.Fatal("weekly fallback or model-specific quota lost")
	}
	client := usageClient()
	client.Transport = usageTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(strings.Repeat(" ", (64<<10)+1))), Header: make(http.Header)}, nil
	})
	if p := fetchUsage(t.Context(), client, "fixture", ""); p.Status != tool.ProbeError || p.UsageReported {
		t.Fatal("oversized response accepted")
	}
}

func TestUsageNeverRenewsOrBorrowsNativeCredentials(t *testing.T) {
	home := testutil.Sandbox(t)
	dir := filepath.Join(home, "work")
	path := filepath.Join(dir, ".credentials.json")
	credential := `{"claudeAiOauth":{"accessToken":"fixture-expired","refreshToken":"never-use","expiresAt":1}}`
	testutil.Write(t, path, credential)
	testutil.Write(t, filepath.Join(home, ".claude", ".credentials.json"), `{"claudeAiOauth":{"accessToken":"another-account"}}`)
	a := New()
	p := a.Usage(t.Context(), tool.Home{Dir: dir, EnvValue: dir})
	if p.Status != tool.ProbeError || !strings.Contains(p.UsageError, "expired") || p.UsageReported {
		t.Fatal("expired native login was not preserved")
	}
	if got := testutil.Read(t, path); got != credential {
		t.Fatal("usage changed native credentials")
	}
	if p := a.Usage(t.Context(), tool.Home{Dir: filepath.Join(home, "missing"), EnvValue: "custom"}); p.Status != tool.ProbeError || p.UsageReported {
		t.Fatal("missing custom profile borrowed another account's token")
	}
	for _, key := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN"} {
		p := a.Usage(t.Context(), tool.Home{Dir: dir, ProfileEnv: map[string]string{key: "override"}})
		if p.Status != tool.ProbeError || !strings.Contains(p.Detail, "override") {
			t.Fatalf("%s override borrowed the native subscription", key)
		}
	}
	if info, err := os.Stat(path); err != nil || info.Size() != int64(len(credential)) {
		t.Fatal("native credential file lost")
	}
}

func TestUsageRequestHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	client := usageClient()
	client.Transport = usageTransport(func(r *http.Request) (*http.Response, error) {
		cancel()
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	defer cancel()
	if p := fetchUsage(ctx, client, "fixture", ""); p.Status != tool.ProbeError || p.UsageReported || client.Timeout > 10*time.Second {
		t.Fatal("cancelled quota request published a new measurement or lacks a bounded timeout")
	}
}

func TestUsageReadsModelLimitsAndUsableResets(t *testing.T) {
	now := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	groups, resets := parseExtras([]byte(`{
		"limits":[{"kind":"weekly_all","percent_precise":96.7},{"kind":"weekly_scoped","percent_precise":100.0,"resets_at":"2026-12-06T04:00:00+00:00","scope":{"model":{"id":null,"display_name":"Fable"}}}],
		"cedar_ember":{"eligible":true,"grants":[
			{"id":"full-reset-2611","label":"One full limit reset","type":"full","resets_left":1,"starts_at":"2026-11-10T21:30:00+00:00","ends_at":"2026-12-10T22:00:00+00:00","paused":false,"usable_now":true,"gives_back_weekly":false},
			{"id":"launch-fable","label":"Fable reset","type":"full","resets_left":0,"ends_at":"2027-03-09T07:59:00+00:00","usable_now":false,"gives_back_weekly":true},
			{"id":"launch-fable-6mo","label":"Fable reset at 6 months","type":"full","resets_left":1,"ends_at":"2027-03-09T07:59:00+00:00","usable_now":true,"gives_back_weekly":true},
			{"id":"expired","type":"full","resets_left":1,"ends_at":"2026-12-01T00:00:00+00:00","usable_now":true},
			{"id":"paused","type":"full","resets_left":1,"paused":true,"usable_now":true}]}}`), now)
	if len(groups) != 1 || groups[0].Name != "Fable" || groups[0].Windows[0].Percent != 100 || groups[0].Windows[0].ResetsAt.IsZero() {
		t.Fatalf("model-scoped limit lost: %+v", groups)
	}
	if resets == nil || resets.Available != 2 || len(resets.Credits) != 2 || resets.Credits[0].Kind != "full" || resets.Credits[1].Kind != "fable" || resets.Credits[0].ExpiresAt.IsZero() {
		t.Fatalf("usable resets miscounted: %+v", resets)
	}
	if _, r := parseExtras([]byte(`{"cedar_ember":{"eligible":false,"ineligible_reason":"surface","grants":[]}}`), now); r != nil {
		t.Fatal("an ineligible inventory was reported as an empty balance")
	}
	if _, r := parseExtras([]byte(`{"cedar_ember":{"eligible":true,"grants":[{"id":"used","resets_left":0,"usable_now":false}]}}`), now); r == nil || r.Available != 0 {
		t.Fatal("an exhausted inventory was reported as unavailable")
	}
}

// Legacy model windows stay in the account's windows for display, marked as
// one model's own so routing leaves them out; the account's are not.
func TestLegacyModelWindowsAreModelScoped(t *testing.T) {
	windows, ok := parseUsage([]byte(`{"five_hour":{"utilization":4},"seven_day":{"utilization":10},"seven_day_opus":{"utilization":100},"seven_day_sonnet":{"utilization":99}}`))
	if !ok || len(windows) != 4 {
		t.Fatalf("parsed %+v", windows)
	}
	for _, w := range windows {
		if want := w.Label == "Opus 7d" || w.Label == "Sonnet 7d"; w.ModelScoped() != want {
			t.Errorf("%s: model scoped %v", w.Label, w.ModelScoped())
		}
	}
}

func TestRateLimitedUsageAsksForARest(t *testing.T) {
	for _, tc := range []struct {
		retryAfter string
		want       time.Duration
	}{{"", 0}, {"invalid", 0}, {"120", UsageInterval}, {"0", UsageInterval}, {"7200", 2 * time.Hour}} {
		client := usageClient()
		client.Transport = usageTransport(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {tc.retryAfter}}, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		})
		if p := fetchUsage(t.Context(), client, "fixture-secret", ""); !p.UsageRateLimited || p.UsageRest != tc.want || p.UsageError != UsageWaitMessage {
			t.Errorf("Retry-After %q: got %+v, want a rate limit with rest %v", tc.retryAfter, p, tc.want)
		}
	}
	now := time.Date(2026, 10, 21, 7, 0, 0, 0, time.UTC)
	if got := usageRest("Wed, 21 Oct 2026 07:28:00 GMT", now); got != 28*time.Minute {
		t.Fatalf("HTTP date: rest %v, want 28m", got)
	}
}
