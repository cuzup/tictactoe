package protocol

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

// TestRoundTrip checks that several messages written by an Encoder come
// back identical from a Decoder, followed by io.EOF.
//
// Example:
//
//	Encode(hello), Encode(move 0) → Decode() hello, Decode() move 0, Decode() EOF
func TestRoundTrip(t *testing.T) {
	msgs := []Msg{
		NewHello("alice"),
		NewMove(0),
		NewState("X........", "O", IntPtr(0)),
		NewGameOver(ResultDraw, ReasonDraw, "XOXXOOOXX"),
		NewError(CodeBadCell, "cell 9 is outside 0..8"),
	}

	var buf bytes.Buffer
	enc := NewEncoder(&buf)
	for _, m := range msgs {
		if err := enc.Encode(m); err != nil {
			t.Fatalf("Encode(%+v): %v", m, err)
		}
	}
	if got := strings.Count(buf.String(), "\n"); got != len(msgs) {
		t.Fatalf("wrote %d lines, want %d:\n%s", got, len(msgs), buf.String())
	}

	dec := NewDecoder(&buf)
	for i, want := range msgs {
		got, err := dec.Decode()
		if err != nil {
			t.Fatalf("Decode #%d: %v", i, err)
		}
		if !sameMsg(got, want) {
			t.Errorf("Decode #%d = %+v, want %+v", i, got, want)
		}
	}
	if _, err := dec.Decode(); err != io.EOF {
		t.Fatalf("Decode at end = %v, want io.EOF", err)
	}
}

// sameMsg compares two messages field by field, following the *int
// pointers so two different pointers to 0 count as equal.
//
// Example:
//
//	sameMsg(NewMove(0), NewMove(0)) // true, even though the pointers differ
func sameMsg(a, b Msg) bool {
	ca, cb, la, lb := a.Cell, b.Cell, a.LastMove, b.LastMove
	a.Cell, b.Cell, a.LastMove, b.LastMove = nil, nil, nil, nil
	return a == b && sameIntPtr(ca, cb) && sameIntPtr(la, lb)
}

// sameIntPtr reports whether two *int are both nil or point to equal values.
//
// Example:
//
//	sameIntPtr(IntPtr(3), IntPtr(3)) // true
//	sameIntPtr(nil, IntPtr(0))       // false
func sameIntPtr(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// TestDecodeSkipsBlankLines checks that empty or whitespace-only lines
// (e.g. pressing Enter in nc) are ignored, including Windows "\r\n".
//
// Example:
//
//	"\n  \n{"type":"quit"}\r\n" → quit, then EOF
func TestDecodeSkipsBlankLines(t *testing.T) {
	dec := NewDecoder(strings.NewReader("\n  \n{\"type\":\"quit\"}\r\n\n"))
	m, err := dec.Decode()
	if err != nil || m.Type != TypeQuit {
		t.Fatalf("Decode = %+v, %v; want quit", m, err)
	}
	if _, err := dec.Decode(); err != io.EOF {
		t.Fatalf("second Decode = %v, want io.EOF", err)
	}
}

// TestDecodeErrors checks each kind of bad input maps to the right error.
//
// Example:
//
//	"hello\n"        → ErrBadJSON
//	5 KiB of "a"     → ErrLineTooLong
//	""               → io.EOF
func TestDecodeErrors(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want error
	}{
		{"empty input", "", io.EOF},
		{"only blank lines", "\n\n", io.EOF},
		{"garbage", "hello\n", ErrBadJSON},
		{"JSON but not an object", "[1,2,3]\n", ErrBadJSON},
		{"wrong field type", `{"type":"move","cell":"four"}` + "\n", ErrBadJSON},
		{"cut off at EOF", `{"type":"mo`, ErrBadJSON},
		{"5 KiB line", strings.Repeat("a", 5*1024) + "\n", ErrLineTooLong},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewDecoder(strings.NewReader(tt.in)).Decode()
			if !errors.Is(err, tt.want) {
				t.Fatalf("Decode(%.20q...) error = %v, want %v", tt.in, err, tt.want)
			}
		})
	}
}

// TestDecodeLongButValidLine checks that a line just under the limit is
// still accepted.
//
// Example:
//
//	{"type":"hello","name":"aaaa…(4000 chars)"} → OK
func TestDecodeLongButValidLine(t *testing.T) {
	line := `{"type":"hello","name":"` + strings.Repeat("a", 4000) + `"}` + "\n"
	m, err := NewDecoder(strings.NewReader(line)).Decode()
	if err != nil {
		t.Fatalf("Decode of %d-byte line: %v", len(line), err)
	}
	if len(m.Name) != 4000 {
		t.Fatalf("name length = %d, want 4000", len(m.Name))
	}
}

// TestDecodeReadError checks that a read error from the stream (like a
// network failure) is returned as is.
//
// Example:
//
//	reader fails with "boom" → Decode() error "boom"
func TestDecodeReadError(t *testing.T) {
	boom := errors.New("boom")
	_, err := NewDecoder(failingReader{boom}).Decode()
	if !errors.Is(err, boom) {
		t.Fatalf("Decode error = %v, want %v", err, boom)
	}
}

// failingReader is an io.Reader that always fails with err.
type failingReader struct{ err error }

// Read always returns the stored error.
//
// Example:
//
//	failingReader{io.ErrUnexpectedEOF}.Read(buf) // 0, io.ErrUnexpectedEOF
func (r failingReader) Read([]byte) (int, error) { return 0, r.err }

// failingWriter is an io.Writer that always fails with err.
type failingWriter struct{ err error }

// Write always returns the stored error.
//
// Example:
//
//	failingWriter{io.ErrClosedPipe}.Write(buf) // 0, io.ErrClosedPipe
func (w failingWriter) Write([]byte) (int, error) { return 0, w.err }

// TestEncodeWriteError checks that a failed write is reported. Without
// the Flush inside Encode the error would stay hidden in the buffer.
//
// Example:
//
//	writer fails with "closed" → Encode() error "closed"
func TestEncodeWriteError(t *testing.T) {
	closed := errors.New("closed")
	if err := NewEncoder(failingWriter{closed}).Encode(NewQuit()); !errors.Is(err, closed) {
		t.Fatalf("Encode error = %v, want %v", err, closed)
	}
}
