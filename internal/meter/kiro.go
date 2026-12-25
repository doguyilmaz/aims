package meter

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/proc"
	"github.com/doguyilmaz/aims/internal/tool"
)

// kiro has no command that prints usage, so it calls GetUsageLimits, the API
// behind kiro-cli's own /usage, with the token kiro-cli keeps. aims only
// reads that token; sign-in and renewal are left to kiro-cli.
type kiro struct{}

const (
	KiroSignedOut    = "Kiro is signed out. Run kiro-cli login to sign in."
	KiroLoginEnded   = "Kiro's login has ended. Run kiro-cli login to sign in."
	KiroRenewPending = "kiro-cli has not renewed Kiro's access yet; the last numbers are kept."
	KiroLoginMethod  = "aims cannot read Kiro usage for this kind of Kiro sign-in yet."
	// Older caches hold this for any expired access token, renewable or not.
	kiroLegacyExpired = "kiro-cli's login ran out; open kiro-cli to renew it"
)

func (kiro) ID() string    { return "kiro" }
func (kiro) Title() string { return "Kiro" }
func (kiro) Bin() string   { return "kiro-cli" }

func (kiro) OpenArgs(_ []string, prompt string) []string { return []string{"chat", prompt} }

// kiroDB is kiro-cli's database under the home folder of env.
func kiroDB(env []string) string {
	if runtime.GOOS == "darwin" {
		return filepath.Join(homeIn(env), "Library", "Application Support", "kiro-cli", "data.sqlite3")
	}
	if d := getenv(env, "XDG_DATA_HOME"); d != "" {
		return filepath.Join(d, "kiro-cli", "data.sqlite3")
	}
	return filepath.Join(homeIn(env), ".local", "share", "kiro-cli", "data.sqlite3")
}

// kiroLogin is what kiro-cli's database holds about its login.
type kiroLogin struct {
	Token   string // kirocli:odic:token, Builder ID and IAM Identity Center
	Other   bool   // a social or external IdP login, whose token aims does not read
	Profile string // api.codewhisperer.profile
}

// kiroState is what a saved login allows: a usage call, or a message.
type kiroState struct {
	Access, ARN string
	Error       string
	Renew       bool // only the access token is out of date
}

// kiroCheck decides from the saved login alone. An access token lasts an
// hour; with a refresh token beside it kiro-cli renews it the next time it
// runs, so it is not a sign-in.
func kiroCheck(l kiroLogin, now time.Time) kiroState {
	if l.Token == "" {
		if l.Other {
			return kiroState{Error: KiroLoginMethod}
		}
		return kiroState{Error: KiroSignedOut}
	}
	var tok struct {
		Access  string    `json:"access_token"`
		Refresh string    `json:"refresh_token"`
		Expires time.Time `json:"expires_at"`
	}
	var prof struct {
		ARN string `json:"arn"`
	}
	if json.Unmarshal([]byte(l.Token), &tok) != nil || json.Unmarshal([]byte(l.Profile), &prof) != nil || tok.Access == "" || prof.ARN == "" {
		return kiroState{Error: "kiro-cli's saved login is not readable"}
	}
	if !tok.Expires.IsZero() && !tok.Expires.After(now) {
		if tok.Refresh == "" {
			return kiroState{Error: KiroLoginEnded}
		}
		return kiroState{Error: KiroRenewPending, Renew: true}
	}
	return kiroState{Access: tok.Access, ARN: prof.ARN}
}

func (kiro) Read(ctx context.Context, bin string, env []string) Reading {
	if _, err := os.Stat(kiroDB(env)); os.IsNotExist(err) {
		if getenv(env, "KIRO_API_KEY") != "" {
			return Reading{Error: KiroLoginMethod}
		}
		return Reading{Error: KiroSignedOut}
	}
	l, err := kiroLoad(ctx, env)
	if err != nil {
		return Reading{Error: "could not read Kiro’s local login database with sqlite3"}
	}
	if l.Token == "" && getenv(env, "KIRO_API_KEY") != "" {
		l.Other = true
	}
	s := kiroCheck(l, time.Now())
	if s.Renew {
		// whoami loads the login the way kiro-cli's commands do, giving
		// kiro-cli the chance to renew the access token itself. Only the
		// saved login read again afterwards decides; whoami may answer no
		// account for a renewal that merely failed.
		if kiroWhoami(ctx, bin, env) != kiroAccountUnknown {
			if l, err := kiroLoad(ctx, env); err == nil {
				if again := kiroCheck(l, time.Now()); again.Error == "" || again.Error == KiroSignedOut || again.Error == KiroLoginEnded {
					s = again
				}
			}
		}
	}
	if s.Error != "" {
		return Reading{Error: s.Error}
	}
	raw, err := kiroUsage(ctx, kiroEndpoints(s.ARN), s.Access, s.ARN)
	if errors.Is(err, errKiroAccess) {
		return Reading{Error: KiroRenewPending}
	}
	if err != nil {
		return Reading{Error: "kiro: " + err.Error()}
	}
	return parseKiro(raw)
}

func kiroLoad(ctx context.Context, env []string) (kiroLogin, error) {
	db, sqlEnv := kiroDB(env), env
	if sqlEnv == nil {
		sqlEnv = os.Environ()
	}
	q := func(sql string) (string, error) {
		out, code, err := proc.OutputContext(ctx, "sqlite3", []string{"-readonly", db, sql}, sqlEnv, 5*time.Second)
		if err == nil && code != 0 {
			err = fmt.Errorf("sqlite3 exited %d", code)
		}
		return strings.TrimSpace(out), err
	}
	var l kiroLogin
	var err error
	if l.Token, err = q("select value from auth_kv where key='kirocli:odic:token'"); err != nil {
		return l, err
	}
	other, err := q("select count(*) from auth_kv where key in ('kirocli:social:token','kirocli:external-idp:token') and length(value) > 0")
	if err != nil {
		return l, err
	}
	l.Other = other != "" && other != "0"
	l.Profile, _ = q("select value from state where key='api.codewhisperer.profile'")
	return l, nil
}

type kiroAccount int

const (
	kiroAccountUnknown kiroAccount = iota
	kiroAccountNone
	kiroAccountSome
)

const kiroWhoamiTimeout = 15 * time.Second

// kiroWhoami asks kiro-cli whether it is signed in. The answer holds the
// account's email, so only its shape is read and nothing of it is kept.
func kiroWhoami(ctx context.Context, bin string, env []string) kiroAccount {
	if bin == "" {
		return kiroAccountUnknown
	}
	dir, err := workDir()
	if err != nil {
		return kiroAccountUnknown
	}
	ctx, cancel := context.WithTimeout(ctx, kiroWhoamiTimeout)
	defer cancel()
	cmd, err := proc.CommandContext(ctx, bin, []string{"whoami", "--format", "json"}, env)
	if err != nil {
		return kiroAccountUnknown
	}
	cmd.Dir = dir
	cmd.WaitDelay = time.Second
	out, _ := cmd.Output()
	if ctx.Err() != nil {
		return kiroAccountUnknown
	}
	return kiroWhoamiAccount(out)
}

// kiroWhoamiAccount reads the first JSON value whoami prints; text follows
// it. Signed out is {"account":null}; signed in names the account type.
func kiroWhoamiAccount(out []byte) kiroAccount {
	var doc map[string]json.RawMessage
	if json.NewDecoder(bytes.NewReader(out)).Decode(&doc) != nil {
		return kiroAccountUnknown
	}
	if v, ok := doc["account"]; ok && string(v) == "null" && len(doc) == 1 {
		return kiroAccountNone
	}
	if _, ok := doc["accountType"]; ok {
		return kiroAccountSome
	}
	return kiroAccountUnknown
}

// errKiroAccess is Kiro refusing the saved access token. That alone does not
// tell a revoked login from one kiro-cli has yet to renew.
var errKiroAccess = errors.New("access refused")

var regionRe = regexp.MustCompile(`^[a-z]{2}(-[a-z]+)+-\d$`)

// kiroHosts are the hosts that replace the AWS ones, by the profile's region.
// Kiro serves eu-west-1 from eu-central-1.
var kiroHosts = map[string]string{
	"us-east-1":     "https://management.us-east-1.kiro.dev/",
	"eu-central-1":  "https://management.eu-central-1.kiro.dev/",
	"eu-west-1":     "https://management.eu-central-1.kiro.dev/",
	"us-gov-east-1": "https://management.us-gov-east-1.kiro.dev/",
	"us-gov-west-1": "https://management.us-gov-west-1.kiro.dev/",
}

// kiroEndpoints are the services of the profile's region, in the order to ask.
func kiroEndpoints(arn string) []string {
	region := "us-east-1"
	if parts := strings.Split(arn, ":"); len(parts) >= 4 && regionRe.MatchString(parts[3]) {
		region = parts[3]
	}
	out := []string{"https://q." + region + ".amazonaws.com/"}
	if region == "us-east-1" {
		out[0] = "https://codewhisperer.us-east-1.amazonaws.com/"
	}
	if host := kiroHosts[region]; host != "" {
		out = append(out, host)
	}
	return out
}

// kiroStatus is an HTTP status other than 200.
type kiroStatus struct {
	code int
	text string
}

func (e kiroStatus) Error() string { return "usage request failed (" + e.text + ")" }

// kiroGone reports a host that no longer serves the usage call.
func kiroGone(err error) bool {
	if dns, ok := errors.AsType[*net.DNSError](err); ok {
		return dns.IsNotFound
	}
	st, ok := errors.AsType[kiroStatus](err)
	return ok && (st.code == http.StatusNotFound || st.code == http.StatusGone)
}

// kiroUsage asks the first endpoint, and the next one only when a host is gone.
func kiroUsage(ctx context.Context, endpoints []string, token, arn string) (raw []byte, err error) {
	for _, url := range endpoints {
		if raw, err = kiroAsk(ctx, url, token, arn); !kiroGone(err) {
			break
		}
	}
	return raw, err
}

func kiroAsk(ctx context.Context, url, token, arn string) ([]byte, error) {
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
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		return nil, errKiroAccess
	}
	if res.StatusCode != http.StatusOK {
		return nil, kiroStatus{res.StatusCode, res.Status}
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

			Trial   *kiroGrant  `json:"freeTrialInfo"`
			Bonuses []kiroGrant `json:"bonuses"`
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
		var amount *Amount
		if u.Used != nil && *u.Used >= u.Over && u.Over >= 0 {
			plan := *u.Used - u.Over
			amount = &Amount{Used: *u.Used, Limit: u.Limit, Unit: name}
			w.PercentUnknown = false
			w.Percent = pct(plan, u.Limit)
			detail = fmt.Sprintf("%g of %g %s", plan, u.Limit, name)
			if u.Over > 0 {
				detail += fmt.Sprintf(", %g over", u.Over)
			}
		}
		if u.Trial != nil {
			detail += u.Trial.note("free trial")
		}
		for _, b := range u.Bonuses {
			detail += b.note(cmp.Or(b.Name, "bonus"))
		}
		r.Rows = append(r.Rows, Row{Name: name, Windows: []tool.Window{w}, Detail: detail, Amount: amount})
	}
	if len(r.Rows) == 0 {
		return Reading{Error: "Kiro did not report a usable allowance"}
	}
	return r
}

// kiroGrant is a free trial or a bonus: credits beside the plan's own.
type kiroGrant struct {
	Name        string   `json:"displayName"`
	Status      string   `json:"status"`
	TrialStatus string   `json:"freeTrialStatus"`
	Expires     float64  `json:"expiresAt"`
	TrialExpiry float64  `json:"freeTrialExpiry"`
	Used        *float64 `json:"currentUsageWithPrecision"`
	UsedWhole   float64  `json:"currentUsage"`
	Limit       *float64 `json:"usageLimitWithPrecision"`
	LimitWhole  float64  `json:"usageLimit"`
}

// note says how much of the grant is left, "" for one that is used up or over.
func (g kiroGrant) note(name string) string {
	used, limit := g.UsedWhole, g.LimitWhole
	if g.Used != nil {
		used = *g.Used
	}
	if g.Limit != nil {
		limit = *g.Limit
	}
	left := math.Round((limit-used)*100) / 100
	status := cmp.Or(g.Status, g.TrialStatus, "ACTIVE")
	ends := tool.ParseTime(cmp.Or(g.Expires, g.TrialExpiry))
	if left <= 0 || used < 0 || status != "ACTIVE" || !ends.IsZero() && !ends.After(config.Now()) {
		return ""
	}
	return fmt.Sprintf(" · %s: %g left", name, left)
}
