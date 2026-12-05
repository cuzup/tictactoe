package server

import (
	"errors"
	"io"
	"log"
	"net"

	"github.com/cuzup/tiktactoe/internal/protocol"
)

// ListenAndEcho is a temporary practice server: it accepts connections on
// addr and sends every message straight back to whoever sent it. Each
// connection gets its own goroutine, so many clients work at once.
//
// Example:
//
//	go ListenAndEcho(":7777")
//	// nc localhost 7777
//	// > {"type":"hello","name":"a"}
//	// < {"type":"hello","name":"a"}
func ListenAndEcho(addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer ln.Close()
	log.Printf("echo server listening on %s", ln.Addr())

	for {
		conn, err := ln.Accept()
		if err != nil {
			return err
		}
		go echo(conn) // without "go", a second client would wait for the first to leave
	}
}

// echo reads messages from one connection and writes each one back until
// the client disconnects or sends something unreadable.
//
// Example:
//
//	client sends {"type":"move","cell":4} → client receives {"type":"move","cell":4}
func echo(conn net.Conn) {
	defer conn.Close()
	log.Printf("connect %s", conn.RemoteAddr())

	dec := protocol.NewDecoder(conn)
	enc := protocol.NewEncoder(conn)
	for {
		m, err := dec.Decode()
		if err != nil {
			if !errors.Is(err, io.EOF) {
				log.Printf("read %s: %v", conn.RemoteAddr(), err)
			}
			break
		}
		if err := enc.Encode(m); err != nil {
			log.Printf("write %s: %v", conn.RemoteAddr(), err)
			break
		}
	}
	log.Printf("disconnect %s", conn.RemoteAddr())
}
