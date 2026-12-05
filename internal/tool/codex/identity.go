package codex

import (
	"context"
	"errors"

	"github.com/doguyilmaz/aims/internal/tool"
)

var _ tool.Identifier = (*Adapter)(nil)

// Identity is the account the free account read reports.
func (*Adapter) Identity(ctx context.Context, h tool.Home) (tool.Identity, error) {
	p := probe(ctx, h, false)
	if p.Email == "" {
		if p.Detail != "" {
			return tool.Identity{}, errors.New(p.Detail)
		}
		return tool.Identity{}, errors.New("Codex reported no account")
	}
	return tool.Identity{Email: p.Email, Plan: p.Plan}, nil
}
