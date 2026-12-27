package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

type recordingWriter chan string

func (w recordingWriter) Write(p []byte) (int, error) {
	w <- string(p)
	return len(p), nil
}

func TestReceiveAndShutdown(t *testing.T) {
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out := make(recordingWriter, 4)
	done := make(chan error, 1)
	go func() { done <- serve(ctx, conn, out) }()
	client, err := net.Dial("udp", conn.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if _, err := client.Write(nil); err != nil {
		t.Fatal(err)
	}
	for _, message := range []string{
		"<134>Dec 28 12:00:00 router haproxy[1]: request",
		"<134>1 2026-12-28T12:00:00Z router haproxy 1 - - request\n",
		strings.Repeat("x", 60000),
	} {
		if _, err := client.Write([]byte(message)); err != nil {
			t.Fatal(err)
		}
		want := message
		if !strings.HasSuffix(want, "\n") {
			want += "\n"
		}
		select {
		case got := <-out:
			if got != want {
				t.Fatalf("output mismatch: got %d bytes, want %d", len(got), len(want))
			}
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for stdout")
		}
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("listener did not stop on cancellation")
	}
}

func TestCLI(t *testing.T) {
	for _, args := range [][]string{{"-port=0"}, {"-port=65536"}, {"-port=-1"}, {"-port=abc"}, {"extra"}} {
		if err := run(context.Background(), args, io.Discard); err == nil {
			t.Errorf("expected error for %v", args)
		}
	}
	var out bytes.Buffer
	if err := run(context.Background(), []string{"-help"}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "default 514") {
		t.Fatalf("help does not document default port: %s", out.String())
	}
}

type failingWriter struct{ err error }

func (w failingWriter) Write(p []byte) (int, error) { return 0, w.err }

func TestOutputFailure(t *testing.T) {
	for _, writeErr := range []error{errors.New("stdout unavailable"), nil} {
		conn, err := net.ListenPacket("udp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		done := make(chan error, 1)
		go func() { done <- serve(ctx, conn, failingWriter{writeErr}) }()
		_, err = conn.WriteTo([]byte("message"), conn.LocalAddr())
		if err != nil {
			cancel()
			conn.Close()
			t.Fatal(err)
		}
		got := <-done
		cancel()
		conn.Close()
		want := writeErr
		if want == nil {
			want = io.ErrShortWrite
		}
		if !errors.Is(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}
