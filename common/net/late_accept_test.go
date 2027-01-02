package net

import (
	"context"
	"io"
	"net"
	"testing"
	"time"
)

func TestLateAccept(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	started, release := make(chan struct{}), make(chan struct{})
	wrapped := NewHandleContextListener(context.Background(), ln, func(ctx context.Context, c net.Conn) (net.Conn, error) {
		close(started)
		<-release
		return c, nil
	}, func(v any) { t.Errorf("late completion panicked: %v", v) })
	result := make(chan error, 1)
	go func() { _, err := wrapped.Accept(); result <- err }()
	c, err := net.Dial("tcp4", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	<-started
	if err := wrapped.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-result; err == nil {
		t.Fatal("unexpected accept")
	}
	close(release)
	_ = c.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := c.Read(make([]byte, 1)); err != io.EOF {
		t.Fatal(err)
	}
}
