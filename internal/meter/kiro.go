package meter

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/proc"
	"github.com/doguyilmaz/aims/internal/tool"
)

// kiro has no command that prints usage, so it calls GetUsageLimits, the API
// behind kiro-cli's own /usage, with the token kiro-cli keeps. aims only
// reads that token; sign-in and renewal are left to kiro-cli.
type kiro struct{}

const (
	KiroSignedOut    = "Kiro is signed out. Run kiro-cli login to sign in."
	KiroLoginExpired = "kiro-cli's login ran out; open kiro-cli to renew it"
)

func (kiro) ID() string    { return "kiro" }
func (kiro) Title() string { return "Kiro" }
func (kiro) Bin() string   { return "kiro-cli" }

func kiroDB() string {
	if runtime.GOOS == "darwin" {
		return filepath.Join(fsx.Home(), "Library", "Application Support", "kiro-cli", "data.sqlite3")
	}
	if d := os.Getenv("XDG_DATA_HOME"); d != "" {
		return filepath.Join(d, "kiro-cli", "data.sqlite3")
	}
	return filepath.Join(fsx.Home(), ".local", "share", "kiro-cli", "data.sqlite3")
}

func (kiro) Read(ctx context.Context, _ string) Reading {
	if _, err := os.Stat(kiroDB()); os.IsNotExist(err) {
		return Reading{Error: KiroSignedOut}
	}
	q := func(sql string) (string, error) {
		out, code, err := proc.OutputContext(ctx, "sqlite3", []string{"-readonly", kiroDB(), sql}, os.Environ(), 5*time.Second)
		if err == nil && code != 0 {
			err = fmt.Errorf("sqlite3 exited %d", code)
		}
		return strings.TrimSpace(out), err
	}
	tokRaw, err := q("select value from auth_kv where key='kirocli:odic:token'")
	if err != nil {
		return Reading{Error: "could not read Kiro’s local login database with sqlite3"}
	}
	if tokRaw == "" {
		return Reading{Error: KiroSignedOut}
	}
	profRaw, _ := q("select value from state where key='api.codewhisperer.profile'")
	var tok struct {
		Access  string    `json:"access_token"`
		Expires time.Time `json:"expires_at"`
	}
	var prof struct {
		ARN string `json:"arn"`
	}
	if json.Unmarshal([]byte(tokRaw), &tok) != nil || json.Unmarshal([]byte(profRaw), &prof) != nil || tok.Access == "" || prof.ARN == "" {
		return Reading{Error: "kiro-cli's saved login is not readable"}
	}
	if !tok.Expires.IsZero() && !tok.Expires.After(time.Now()) {
		return Reading{Error: KiroLoginExpired}
	}
	raw, err := kiroUsage(ctx, kiroEndpoint(prof.ARN), tok.Access, prof.ARN)
	if err != nil {
		return Reading{Error: "kiro: " + err.Error()}
	}
	return parseKiro(raw)
}

var regionRe = regexp.MustCompile(`^[a-z]{2}(-[a-z]+)+-\d$`)

// kiroEndpoint is the service of the profile's region.
func kiroEndpoint(arn string) string {
	parts := strings.Split(arn, ":")
	if len(parts) < 4 || parts[3] == "us-east-1" || !regionRe.MatchString(parts[3]) {
		return "https://codewhisperer.us-east-1.amazonaws.com/"
	}
	return "https://q." + parts[3] + ".amazonaws.com/"
}

func kiroUsage(ctx context.Context, url, token, arn string) ([]byte, error) {
	body, _ := json.Marshal(map[string]string{"profileArn": arn})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-amz-json-1.0")
	req.Header.Set("X-Amz-Target", "AmazonCodeWhispererService.GetUsageLimits")
	req.Header.Set("Authorization", "Bearer "+token)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("usage request failed (%s)", res.Status)
	}
	return b, err
}

func parseKiro(raw []byte) Reading {
	var doc struct {
		Resets float64 `json:"nextDateReset"`
		Sub    struct {
			Title string `json:"subscriptionTitle"`
		} `json:"subscriptionInfo"`
		Usage []struct {
			Name   string   `json:"displayNamePlural"`
			Used   *float64 `json:"currentUsageWithPrecision"`
			Over   float64  `json:"currentOveragesWithPrecision"`
			Limit  float64  `json:"usageLimitWithPrecision"`
			Resets float64  `json:"nextDateReset"`
		} `json:"usageBreakdownList"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil || len(doc.Usage) == 0 {
		return Reading{Error: "Kiro did not report its usage"}
	}
	r := Reading{Plan: doc.Sub.Title}
	for _, u := range doc.Usage {
		if u.Limit <= 0 {
			continue
		}
		w := tool.Window{Label: "month", PercentUnknown: true}
		reset := u.Resets
		if reset <= 0 {
			reset = doc.Resets
		}
		if reset > 0 {
			w.ResetsAt = tool.ParseTime(reset)
		}
		name := strings.ToLower(u.Name)
		if name == "" {
			name = "credits"
		}
		detail := fmt.Sprintf("%g %s allowance", u.Limit, name)
		if u.Used != nil && *u.Used >= u.Over && u.Over >= 0 {
			plan := *u.Used - u.Over
			w.PercentUnknown = false
			w.Percent = pct(plan, u.Limit)
			detail = fmt.Sprintf("%g of %g %s", plan, u.Limit, name)
			if u.Over > 0 {
				detail += fmt.Sprintf(", %g over", u.Over)
			}
		}
		r.Rows = append(r.Rows, Row{Name: name, Windows: []tool.Window{w}, Detail: detail})
	}
	if len(r.Rows) == 0 {
		return Reading{Error: "Kiro did not report a usable allowance"}
	}
	return r
}
