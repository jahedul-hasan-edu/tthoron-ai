// Package ids issues UUIDv7 primary keys (01 §5.1): time-ordered, so keyset pagination on id works.
package ids

import "github.com/google/uuid"

func New() uuid.UUID { return uuid.Must(uuid.NewV7()) }
