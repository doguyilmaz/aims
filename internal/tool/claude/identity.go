package claude

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/doguyilmaz/aims/internal/tool"
)

var _ tool.Identifier = (*Adapter)(nil)

// profileEndpoint is where Claude Code reads the account and organization of
// a login.
const profileEndpoint = "https://api.anthropic.com/api/oauth/profile"

// Identity asks Claude which account the stored login belongs to, with the
// access token as it is: like Usage, it never renews the login.
func (*Adapter) Identity(ctx context.Context, h tool.Home) (tool.Identity, error) {
	for _, key := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN"} {
		if h.ProfileEnv[key] != "" {
			return tool.Identity{}, errors.New("a token override names no account to verify")
		}
	}
	_, credential, _ := readOAuth(ctx, h)
	if credential == nil || credential.AccessToken == "" {
		return tool.Identity{}, errors.New("not logged in")
	}
	if credential.ExpiresAt > 0 && !time.UnixMilli(credential.ExpiresAt).After(time.Now()) {
		return tool.Identity{}, errors.New("the login's access has expired; use this account in Claude Code, then verify again")
	}
	return fetchIdentity(ctx, usageClient(), credential.AccessToken, claudeUserAgent(ctx, h.Bin))
}

func fetchIdentity(ctx context.Context, client *http.Client, token, userAgent string) (tool.Identity, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, profileEndpoint, nil)
	if err != nil {
		return tool.Identity{}, errors.New("the account request could not be prepared")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("anthropic-beta", "oauth-2025-04-20")
	req.Header.Set("Accept", "application/json")
	if userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}
	response, err := client.Do(req)
	if err != nil {
		return tool.Identity{}, errors.New("Claude could not be reached")
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return tool.Identity{}, errors.New("Claude rejected the login; log in to this account again")
	case http.StatusTooManyRequests:
		return tool.Identity{}, errors.New("Claude is rate limiting account reads; try again later")
	default:
		return tool.Identity{}, errors.New("Claude did not answer the account read")
	}
	const limit = 64 << 10
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || len(body) > limit {
		return tool.Identity{}, errors.New("Claude returned an unreadable account")
	}
	var doc struct {
		Account struct {
			Email string `json:"email"`
		} `json:"account"`
		Organization struct {
			Type string `json:"organization_type"`
		} `json:"organization"`
	}
	if json.Unmarshal(body, &doc) != nil || doc.Account.Email == "" {
		return tool.Identity{}, errors.New("Claude returned no account email")
	}
	plan := planKind(doc.Organization.Type)
	if plan == "" && strings.Contains(strings.ToLower(doc.Organization.Type), "free") {
		plan = "free"
	}
	return tool.Identity{Email: doc.Account.Email, Plan: plan}, nil
}
