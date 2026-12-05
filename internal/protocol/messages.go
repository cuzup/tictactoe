package protocol

import "time"

// Version is the protocol version a client sends in "hello". The server
// rejects any other value with CodeBadVersion.
const Version = 1

// MsgType names a kind of message; it goes in the "type" field of every
// message.
type MsgType string

// Message types. Client → server first, then server → client.
const (
	TypeHello   MsgType = "hello"   // {name, version}
	TypeMove    MsgType = "move"    // {cell}
	TypeRequeue MsgType = "requeue" // {}: play another game
	TypeQuit    MsgType = "quit"    // {}: leave

	TypeWelcome    MsgType = "welcome"     // {player_id}
	TypeWaiting    MsgType = "waiting"     // {}: in the queue
	TypeMatchStart MsgType = "match_start" // {game_id, you, opponent}
	TypeState      MsgType = "state"       // {board, turn, last_move?}
	TypeGameOver   MsgType = "game_over"   // {result, reason, board}
	TypeError      MsgType = "error"       // {code, msg}
)

// Code is a machine-readable error code sent in "error" messages.
type Code string

// Error codes.
const (
	CodeBadMessage        Code = "bad_message"        // not valid JSON, or unknown/unexpected type
	CodeBadVersion        Code = "bad_version"        // hello.version != Version
	CodeHandshakeRequired Code = "handshake_required" // something other than hello came first
	CodeNotYourTurn       Code = "not_your_turn"
	CodeBadCell           Code = "bad_cell" // cell outside 0..8
	CodeCellTaken         Code = "cell_taken"
	CodeGameOver          Code = "game_over" // move sent after the game ended
	CodeServerFull        Code = "server_full"
)

// Result is how a finished game ended from the receiver's point of view.
type Result string

// Game results.
const (
	ResultWin  Result = "win"
	ResultLose Result = "lose"
	ResultDraw Result = "draw"
)

// Reason says why a game ended.
type Reason string

// Game-over reasons.
const (
	ReasonLine         Reason = "line"          // someone got three in a row
	ReasonDraw         Reason = "draw"          // board full, no line
	ReasonOpponentLeft Reason = "opponent_left" // the other player disconnected or quit
	ReasonTimeout      Reason = "timeout"       // someone ran out of time for their turn
	ReasonShutdown     Reason = "shutdown"      // the server is stopping
)

// Msg is every message in the protocol, in both directions. Each message
// type only fills in the fields it needs; omitempty leaves the rest out of
// the JSON. One flat struct is simpler than a type per message when there
// are only about ten.
//
// Example (one JSON line on the wire):
//
//	Msg{Type: TypeMove, Cell: IntPtr(4)}  →  {"type":"move","cell":4}
type Msg struct {
	Type MsgType `json:"type"`

	// client → server
	Name    string `json:"name,omitempty"`
	Version int    `json:"version,omitempty"`
	Cell    *int   `json:"cell,omitempty"` // pointer: 0 is a valid cell, nil means "not sent"

	// server → client
	PlayerID uint64 `json:"player_id,omitempty"`
	GameID   uint64 `json:"game_id,omitempty"`
	You      string `json:"you,omitempty"`      // "X" or "O"
	Opponent string `json:"opponent,omitempty"` // opponent's name
	// TurnTimeoutMs is how long each player has for a move, in
	// milliseconds, so a client can show a countdown.
	TurnTimeoutMs int64  `json:"turn_timeout_ms,omitempty"`
	Board         string `json:"board,omitempty"` // 9 chars of X, O, .
	Turn          string `json:"turn,omitempty"`  // "X" or "O"
	LastMove      *int   `json:"last_move,omitempty"`
	Result        Result `json:"result,omitempty"`
	Reason        Reason `json:"reason,omitempty"`
	Code          Code   `json:"code,omitempty"`
	Text          string `json:"msg,omitempty"` // human-readable error text
}

// IntPtr returns a pointer to a copy of i. Go doesn't allow &4, so this is
// how you fill a *int field in one expression.
//
// Example:
//
//	Msg{Type: TypeMove, Cell: IntPtr(0)} // {"type":"move","cell":0}
func IntPtr(i int) *int {
	return &i
}

// NewHello builds the first message a client sends.
//
// Example:
//
//	NewHello("alice") → {"type":"hello","name":"alice","version":1}
func NewHello(name string) Msg {
	return Msg{Type: TypeHello, Name: name, Version: Version}
}

// NewMove builds a move for the given cell (0..8).
//
// Example:
//
//	NewMove(0) → {"type":"move","cell":0}
func NewMove(cell int) Msg {
	return Msg{Type: TypeMove, Cell: IntPtr(cell)}
}

// NewRequeue builds the "play again" message sent after a game ends.
//
// Example:
//
//	NewRequeue() → {"type":"requeue"}
func NewRequeue() Msg {
	return Msg{Type: TypeRequeue}
}

// NewQuit builds the "I'm leaving" message.
//
// Example:
//
//	NewQuit() → {"type":"quit"}
func NewQuit() Msg {
	return Msg{Type: TypeQuit}
}

// NewWelcome builds the server's reply to a good hello.
//
// Example:
//
//	NewWelcome(7) → {"type":"welcome","player_id":7}
func NewWelcome(playerID uint64) Msg {
	return Msg{Type: TypeWelcome, PlayerID: playerID}
}

// NewWaiting tells a player they are in the queue for an opponent.
//
// Example:
//
//	NewWaiting() → {"type":"waiting"}
func NewWaiting() Msg {
	return Msg{Type: TypeWaiting}
}

// NewMatchStart tells a player a game has begun, which mark they play,
// who the opponent is, and how long each move may take.
//
// Example:
//
//	NewMatchStart(3, "X", "bob", 30*time.Second)
//	→ {"type":"match_start","game_id":3,"you":"X","opponent":"bob","turn_timeout_ms":30000}
func NewMatchStart(gameID uint64, you, opponent string, turnTimeout time.Duration) Msg {
	return Msg{
		Type:          TypeMatchStart,
		GameID:        gameID,
		You:           you,
		Opponent:      opponent,
		TurnTimeoutMs: turnTimeout.Milliseconds(),
	}
}

// NewState sends the current board and whose turn it is. lastMove is nil
// at the start of a game (no move yet).
//
// Example:
//
//	NewState(".........", "X", nil)         → {"type":"state","board":".........","turn":"X"}
//	NewState("....X....", "O", IntPtr(4))   → {"type":"state","board":"....X....","turn":"O","last_move":4}
func NewState(board, turn string, lastMove *int) Msg {
	return Msg{Type: TypeState, Board: board, Turn: turn, LastMove: lastMove}
}

// NewGameOver tells a player how the game ended, why, and the final board.
//
// Example:
//
//	NewGameOver(ResultWin, ReasonLine, "XXXOO....") → {"type":"game_over","board":"XXXOO....","result":"win","reason":"line"}
func NewGameOver(result Result, reason Reason, board string) Msg {
	return Msg{Type: TypeGameOver, Result: result, Reason: reason, Board: board}
}

// NewError builds an error reply with a code for programs and text for
// humans.
//
// Example:
//
//	NewError(CodeCellTaken, "cell 4 is taken") → {"type":"error","code":"cell_taken","msg":"cell 4 is taken"}
func NewError(code Code, text string) Msg {
	return Msg{Type: TypeError, Code: code, Text: text}
}
