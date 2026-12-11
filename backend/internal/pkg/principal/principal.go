// Package principal carries the authenticated caller through ctx (backend/SPEC §5).
package principal

import (
	"context"

	"github.com/google/uuid"
)

type Principal struct {
	UserID, SessionID, WorkspaceID, DeviceID uuid.UUID
	RiskTier                                 string
}

type key struct{}

func With(ctx context.Context, p Principal) context.Context { return context.WithValue(ctx, key{}, p) }

func From(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(key{}).(Principal)
	return p, ok
}
