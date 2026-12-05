package server

import "time"

// Config holds every server setting. Tests pass short timeouts so they run
// fast; the real server fills it from command-line flags.
type Config struct {
	IdleTimeout  time.Duration // max silence from a client before it's dropped
	WriteTimeout time.Duration // max time to write one message to a client
}

// DefaultConfig returns the production settings.
//
// Example:
//
//	cfg := DefaultConfig()
//	cfg.IdleTimeout // 2m0s
func DefaultConfig() Config {
	return Config{
		IdleTimeout:  2 * time.Minute,
		WriteTimeout: 5 * time.Second,
	}
}
