package server

import (
	"context"
	"errors"

	"github.com/cuzup/tiktactoe/internal/protocol"
)

// errSessionOver is the close reason used by the stub session.
var errSessionOver = errors.New("session over")

// runSession runs one game between x and o. For now it's a stub: it
// announces the match to both players and holds them until one leaves or
// the server stops.
//
// Example:
//
//	runSession(ctx, ann, bob)
//	// ann gets match_start{you:"X", opponent:"bob"}
//	// bob gets match_start{you:"O", opponent:"ann"}
func (s *Server) runSession(ctx context.Context, x, o *Player) {
	id := s.nextGame.Add(1)
	x.Send(protocol.NewMatchStart(id, "X", o.Name))
	o.Send(protocol.NewMatchStart(id, "O", x.Name))

	select {
	case <-x.Done():
	case <-o.Done():
	case <-ctx.Done():
	}
	x.Close(errSessionOver)
	o.Close(errSessionOver)
}
