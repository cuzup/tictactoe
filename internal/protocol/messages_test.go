package protocol

import (
	"encoding/json"
	"testing"
	"time"
)

// TestCellZeroIsSent checks the reason Cell is a pointer: cell 0 must
// still appear in the JSON even though omitempty is set.
//
// Example:
//
//	NewMove(0) → {"type":"move","cell":0}   (not {"type":"move"})
func TestCellZeroIsSent(t *testing.T) {
	data, err := json.Marshal(NewMove(0))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(data), `{"type":"move","cell":0}`; got != want {
		t.Fatalf("Marshal(NewMove(0)) = %s, want %s", got, want)
	}
}

// TestPlainIntZeroIsDropped shows the bug the pointer avoids: with a plain
// int and omitempty, the value 0 disappears from the JSON.
//
// Example:
//
//	struct{Cell int `json:",omitempty"`}{0} → {}
func TestPlainIntZeroIsDropped(t *testing.T) {
	type badMove struct {
		Cell int `json:"cell,omitempty"`
	}
	data, err := json.Marshal(badMove{Cell: 0})
	if err != nil {
		t.Fatal(err)
	}
	if got := string(data); got != `{}` {
		t.Fatalf("Marshal = %s, want {} (this is the bug *int prevents)", got)
	}
}

// TestConstructorsJSON checks the exact JSON line each constructor produces,
// so fields a message doesn't use are left out.
//
// Example:
//
//	NewWelcome(7) → {"type":"welcome","player_id":7}
func TestConstructorsJSON(t *testing.T) {
	tests := []struct {
		name string
		msg  Msg
		want string
	}{
		{"hello", NewHello("alice"), `{"type":"hello","name":"alice","version":1}`},
		{"move", NewMove(8), `{"type":"move","cell":8}`},
		{"requeue", NewRequeue(), `{"type":"requeue"}`},
		{"quit", NewQuit(), `{"type":"quit"}`},
		{"welcome", NewWelcome(7), `{"type":"welcome","player_id":7}`},
		{"waiting", NewWaiting(), `{"type":"waiting"}`},
		{"match_start", NewMatchStart(3, "X", "bob", 30*time.Second),
			`{"type":"match_start","game_id":3,"you":"X","opponent":"bob","turn_timeout_ms":30000}`},
		{"state at start", NewState(".........", "X", nil),
			`{"type":"state","board":".........","turn":"X"}`},
		{"state after cell 0", NewState("X........", "O", IntPtr(0)),
			`{"type":"state","board":"X........","turn":"O","last_move":0}`},
		{"game_over", NewGameOver(ResultWin, ReasonLine, "XXXOO...."),
			`{"type":"game_over","board":"XXXOO....","result":"win","reason":"line"}`},
		{"error", NewError(CodeCellTaken, "cell 4 is taken"),
			`{"type":"error","code":"cell_taken","msg":"cell 4 is taken"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := json.Marshal(tt.msg)
			if err != nil {
				t.Fatal(err)
			}
			if got := string(data); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

// TestUnmarshalCell checks that the receiver can tell "cell 0" apart from
// "no cell sent": nil pointer vs pointer to 0.
//
// Example:
//
//	{"type":"move"}          → Cell == nil
//	{"type":"move","cell":0} → *Cell == 0
func TestUnmarshalCell(t *testing.T) {
	var missing Msg
	if err := json.Unmarshal([]byte(`{"type":"move"}`), &missing); err != nil {
		t.Fatal(err)
	}
	if missing.Cell != nil {
		t.Errorf("no cell sent: Cell = %d, want nil", *missing.Cell)
	}

	var zero Msg
	if err := json.Unmarshal([]byte(`{"type":"move","cell":0}`), &zero); err != nil {
		t.Fatal(err)
	}
	if zero.Cell == nil || *zero.Cell != 0 {
		t.Errorf("cell 0 sent: Cell = %v, want pointer to 0", zero.Cell)
	}
}

// TestUnmarshalTypes checks that JSON text lands in the typed string
// fields, so code can compare with the constants directly.
//
// Example:
//
//	{"type":"error","code":"bad_cell"} → m.Type == TypeError, m.Code == CodeBadCell
func TestUnmarshalTypes(t *testing.T) {
	var m Msg
	in := `{"type":"error","code":"bad_cell","msg":"cell 9 is outside 0..8"}`
	if err := json.Unmarshal([]byte(in), &m); err != nil {
		t.Fatal(err)
	}
	if m.Type != TypeError || m.Code != CodeBadCell || m.Text != "cell 9 is outside 0..8" {
		t.Errorf("Unmarshal(%s) = %+v", in, m)
	}
}

// TestIntPtrCopies checks that IntPtr returns a fresh pointer each time,
// so changing one message's cell can't change another's.
//
// Example:
//
//	a, b := IntPtr(1), IntPtr(1)  // a != b, *a == *b
func TestIntPtrCopies(t *testing.T) {
	a, b := IntPtr(1), IntPtr(1)
	if a == b {
		t.Fatal("IntPtr returned the same pointer twice")
	}
	*a = 5
	if *b != 1 {
		t.Fatalf("changing *a changed *b to %d", *b)
	}
}
