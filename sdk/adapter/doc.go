// Package adapter provides the NATS transport facade used by Hearth adapters.
// It owns transport concerns only; vendor state, retries around registration,
// credentials, polling, and upstream checkpoints remain application concerns.
// It also offers small upstream-boundary helpers shared by adapters, such as
// ParseRetryAfter, while cooldown and retry policy stay with the application.
package adapter
