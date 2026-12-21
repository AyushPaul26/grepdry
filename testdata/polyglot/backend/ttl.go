package backend

import (
	"errors"
	"time"
)

// clampTTL converts a requested lifetime into a bounded duration. More detail.
func clampTTL(requested int, def, min, max time.Duration) time.Duration { return def }

// Map applies fn to every item.
func Map[T, U any](
	items []T,
	fn func(T) U, // called once per item
) []U {
	return nil
}

// Client sends requests to the billing service.
type Client struct{}

// Do sends one request, retrying transient failures.
func (Client) Do() {}

func (c *Client) undocumented() {}

// Billing states, in the order an invoice moves through them.
const (
	StateDraft State = iota // not sent yet
	StateSent
	stateHidden
)

// State is an invoice's billing state.
type State int

// ErrClosed means the client was closed.
var ErrClosed = errors.New("closed")

func init() {}

func noDoc() {}
