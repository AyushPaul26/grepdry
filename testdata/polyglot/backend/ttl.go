package backend

import "time"

// clampTTL converts a requested lifetime into a bounded duration. More detail.
func clampTTL(requested int, def, min, max time.Duration) time.Duration { return def }

// Map applies fn to every item.
func Map[T, U any](
	items []T,
	fn func(T) U, // called once per item
) []U {
	return nil
}

type Client struct{}

// Do is skipped because it is a method.
func (Client) Do() {}

func init() {}

func noDoc() {}
