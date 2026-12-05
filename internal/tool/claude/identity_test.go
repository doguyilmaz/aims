package claude

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/doguyilmaz/aims/internal/tool"
)

func profileReply(t *testing.T, status int, body string) *http.Client {
	t.Helper()
	client := usageClient()
	client.Transport = usageTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet || r.URL.String() != profileEndpoint || r.Body != nil || r.Header.Get("Authorization") != "Bearer fixture-secret" {
			t.Fatal("account request changed endpoint, method or authentication")
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header), Request: r}, nil
	})
	return client
}

func TestIdentityReadsTheAccountAndThePlanOfItsOrganization(t *testing.T) {
	for _, c := range []struct{ org, plan string }{{"claude_max", "max"}, {"claude_team", "team"}, {"claude_free", "free"}, {"", ""}} {
		id, err := fetchIdentity(t.Context(), profileReply(t, 200, `{"account":{"email":"a@example.com"},"organization":{"organization_type":"`+c.org+`"}}`), "fixture-secret", "")
		if err != nil || id != (tool.Identity{Email: "a@example.com", Plan: c.plan}) {
			t.Fatalf("%s: got %+v, %v", c.org, id, err)
		}
	}
}

func TestIdentityFailuresNeverPublishResponseText(t *testing.T) {
	for _, status := range []int{200, 301, 401, 403, 429, 500} {
		_, err := fetchIdentity(t.Context(), profileReply(t, status, "fixture-secret provider body"), "fixture-secret", "")
		if err == nil || strings.Contains(err.Error(), "fixture-secret") {
			t.Fatalf("%d: unsafe or missing failure: %v", status, err)
		}
	}
	client := usageClient()
	client.Transport = usageTransport(func(*http.Request) (*http.Response, error) { return nil, errors.New("fixture-secret transport detail") })
	if _, err := fetchIdentity(t.Context(), client, "fixture-secret", ""); err == nil || strings.Contains(err.Error(), "fixture-secret") {
		t.Fatalf("transport failure leaked: %v", err)
	}
}

func TestIdentityRefusesTokenOverrides(t *testing.T) {
	if _, err := (&Adapter{}).Identity(t.Context(), tool.Home{ProfileEnv: map[string]string{"CLAUDE_CODE_OAUTH_TOKEN": "x"}}); err == nil {
		t.Fatal("a token override was verified")
	}
}
