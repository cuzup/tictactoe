package protocol

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// MaxLineSize is the largest message line (in bytes) a Decoder accepts.
// It stops a client from making the server buffer an endless line.
const MaxLineSize = 4096

// Decoder errors. Compare with errors.Is.
//
// Example:
//
//	_, err := dec.Decode()
//	errors.Is(err, ErrBadJSON) // the line wasn't valid JSON
var (
	ErrLineTooLong = errors.New("protocol: line too long")
	ErrBadJSON     = errors.New("protocol: bad JSON")
)

// Decoder reads one JSON message per line from a stream (a TCP connection,
// a file, a string in tests...).
type Decoder struct {
	sc *bufio.Scanner
}

// NewDecoder wraps any io.Reader. The scanner's buffer starts small and
// may grow up to MaxLineSize.
//
// Example:
//
//	dec := NewDecoder(strings.NewReader(`{"type":"quit"}` + "\n"))
//	m, _ := dec.Decode() // m.Type == TypeQuit
func NewDecoder(r io.Reader) *Decoder {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 512), MaxLineSize)
	return &Decoder{sc: sc}
}

// Decode reads the next message. Blank lines are skipped, which is
// friendlier when typing into nc. It returns:
//   - ErrLineTooLong if a line is bigger than MaxLineSize (the stream is
//     unusable after that),
//   - ErrBadJSON (wrapping the json error) if a line isn't a JSON object,
//   - io.EOF when the stream ends cleanly,
//   - any other read error as is (e.g. a deadline timeout).
//
// Example:
//
//	input: {"type":"move","cell":4}\n\nnot json\n
//	Decode() → Msg{Type: move, Cell: 4}, nil
//	Decode() → Msg{}, ErrBadJSON   (the blank line was skipped)
//	Decode() → Msg{}, io.EOF
func (d *Decoder) Decode() (Msg, error) {
	for d.sc.Scan() {
		line := d.sc.Bytes()
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var m Msg
		if err := json.Unmarshal(line, &m); err != nil {
			return Msg{}, fmt.Errorf("%w: %w", ErrBadJSON, err)
		}
		return m, nil
	}
	if err := d.sc.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			return Msg{}, ErrLineTooLong
		}
		return Msg{}, err
	}
	return Msg{}, io.EOF
}

// Encoder writes one JSON message per line.
type Encoder struct {
	w *bufio.Writer
}

// NewEncoder wraps any io.Writer.
//
// Example:
//
//	var buf bytes.Buffer
//	NewEncoder(&buf).Encode(NewQuit()) // buf: {"type":"quit"}\n
func NewEncoder(w io.Writer) *Encoder {
	return &Encoder{w: bufio.NewWriter(w)}
}

// Encode writes m as one JSON line and flushes it, so it's actually sent
// right away instead of sitting in the buffer.
//
// Example:
//
//	enc.Encode(NewMove(4)) // writes {"type":"move","cell":4}\n
func (e *Encoder) Encode(m Msg) error {
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if _, err := e.w.Write(data); err != nil {
		return err
	}
	return e.w.Flush()
}
