package server

import (
	"flag"
	"time"
)

// Config holds every server setting. Tests pass short timeouts so they run
// fast; the real server fills it from command-line flags.
type Config struct {
	Addr      string // where to listen for TCP clients, e.g. ":7777"
	WSAddr    string // where to listen for WebSocket clients (GET /ws); "" turns it off
	WSOrigins string // comma-separated browser origins allowed on /ws, e.g. "localhost:3000"

	HandshakeTimeout time.Duration // time a new client has to send hello
	TurnTimeout      time.Duration // time a player has to make a valid move
	PostGameTimeout  time.Duration // time to send requeue or quit after a game
	IdleTimeout      time.Duration // max silence from a client before it's dropped
	WriteTimeout     time.Duration // max time to write one message to a client
	ShutdownGrace    time.Duration // max wait for clean shutdown before force-closing

	MaxConns      int           // connections allowed at once; more get server_full
	StatsInterval time.Duration // how often to log counters; 0 turns it off
}

// DefaultConfig returns the production settings.
//
// Example:
//
//	cfg := DefaultConfig()
//	cfg.IdleTimeout // 2m0s
func DefaultConfig() Config {
	return Config{
		Addr:             ":7777",
		WSAddr:           ":7778",
		WSOrigins:        "localhost:3000,127.0.0.1:3000",
		HandshakeTimeout: 10 * time.Second,
		TurnTimeout:      30 * time.Second,
		PostGameTimeout:  60 * time.Second,
		IdleTimeout:      2 * time.Minute,
		WriteTimeout:     5 * time.Second,
		ShutdownGrace:    5 * time.Second,
		MaxConns:         10000,
		StatsInterval:    10 * time.Second,
	}
}

// RegisterFlags adds one command-line flag per setting to fs. The current
// values of c become the flag defaults, and parsing fs writes straight
// into c.
//
// Example:
//
//	cfg := DefaultConfig()
//	cfg.RegisterFlags(flag.CommandLine)
//	flag.Parse() // "-turn-timeout 5s" → cfg.TurnTimeout == 5s
func (c *Config) RegisterFlags(fs *flag.FlagSet) {
	fs.StringVar(&c.Addr, "addr", c.Addr, "TCP listen address")
	fs.StringVar(&c.WSAddr, "ws-addr", c.WSAddr, `WebSocket listen address for browsers ("" = off)`)
	fs.StringVar(&c.WSOrigins, "ws-origins", c.WSOrigins, "comma-separated browser origins allowed on /ws (host:port, * allowed)")
	fs.DurationVar(&c.HandshakeTimeout, "handshake-timeout", c.HandshakeTimeout, "time a new client has to send hello")
	fs.DurationVar(&c.TurnTimeout, "turn-timeout", c.TurnTimeout, "time a player has to move")
	fs.DurationVar(&c.PostGameTimeout, "post-game-timeout", c.PostGameTimeout, "time to send requeue or quit after a game")
	fs.DurationVar(&c.IdleTimeout, "idle-timeout", c.IdleTimeout, "drop a client after this long without a message")
	fs.DurationVar(&c.WriteTimeout, "write-timeout", c.WriteTimeout, "max time to write one message")
	fs.DurationVar(&c.ShutdownGrace, "shutdown-grace", c.ShutdownGrace, "max wait for a clean shutdown before force-closing connections")
	fs.IntVar(&c.MaxConns, "max-conns", c.MaxConns, "max connections at once; extra clients get server_full")
	fs.DurationVar(&c.StatsInterval, "stats-interval", c.StatsInterval, "how often to log stats (0 = off)")
}

// withDefaults fills every zero setting with its default, so callers only
// set what they care about. A zero timeout would otherwise mean "expire
// immediately". StatsInterval, WSAddr and WSOrigins are left alone: zero
// or empty there means "off" / "none".
//
// Example:
//
//	Config{WriteTimeout: time.Second}.withDefaults()
//	// → WriteTimeout 1s, IdleTimeout 2m, HandshakeTimeout 10s, ...
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.Addr == "" {
		c.Addr = d.Addr
	}
	setDefault(&c.HandshakeTimeout, d.HandshakeTimeout)
	setDefault(&c.TurnTimeout, d.TurnTimeout)
	setDefault(&c.PostGameTimeout, d.PostGameTimeout)
	setDefault(&c.IdleTimeout, d.IdleTimeout)
	setDefault(&c.WriteTimeout, d.WriteTimeout)
	setDefault(&c.ShutdownGrace, d.ShutdownGrace)
	if c.MaxConns <= 0 {
		c.MaxConns = d.MaxConns
	}
	return c
}

// setDefault replaces *v with def when *v is zero or negative.
//
// Example:
//
//	d := time.Duration(0)
//	setDefault(&d, time.Second) // d == 1s
func setDefault(v *time.Duration, def time.Duration) {
	if *v <= 0 {
		*v = def
	}
}
