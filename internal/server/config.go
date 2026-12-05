package server

import "time"

// Config holds every server setting. Tests pass short timeouts so they run
// fast; the real server fills it from command-line flags.
type Config struct {
	HandshakeTimeout time.Duration // time a new client has to send hello
	TurnTimeout      time.Duration // time a player has to make a valid move
	PostGameTimeout  time.Duration // time to send requeue or quit after a game
	IdleTimeout      time.Duration // max silence from a client before it's dropped
	WriteTimeout     time.Duration // max time to write one message to a client
}

// DefaultConfig returns the production settings.
//
// Example:
//
//	cfg := DefaultConfig()
//	cfg.IdleTimeout // 2m0s
func DefaultConfig() Config {
	return Config{
		HandshakeTimeout: 10 * time.Second,
		TurnTimeout:      30 * time.Second,
		PostGameTimeout:  60 * time.Second,
		IdleTimeout:      2 * time.Minute,
		WriteTimeout:     5 * time.Second,
	}
}

// withDefaults fills every zero setting with its default, so callers only
// set what they care about. A zero timeout would otherwise mean "expire
// immediately".
//
// Example:
//
//	Config{WriteTimeout: time.Second}.withDefaults()
//	// → WriteTimeout 1s, IdleTimeout 2m, HandshakeTimeout 10s
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.HandshakeTimeout <= 0 {
		c.HandshakeTimeout = d.HandshakeTimeout
	}
	if c.TurnTimeout <= 0 {
		c.TurnTimeout = d.TurnTimeout
	}
	if c.PostGameTimeout <= 0 {
		c.PostGameTimeout = d.PostGameTimeout
	}
	if c.IdleTimeout <= 0 {
		c.IdleTimeout = d.IdleTimeout
	}
	if c.WriteTimeout <= 0 {
		c.WriteTimeout = d.WriteTimeout
	}
	return c
}
