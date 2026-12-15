package outbound

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"

	C "github.com/metacubex/mihomo/constant"
	M "github.com/metacubex/sing/common/metadata"
)

type testHysteria2Session struct {
	dial   func() (net.Conn, error)
	packet func() (net.PacketConn, error)
	close  func(error)
}

func (s *testHysteria2Session) DialConn(context.Context, M.Socksaddr) (net.Conn, error) {
	return s.dial()
}

func (s *testHysteria2Session) ListenPacket(context.Context) (net.PacketConn, error) {
	return s.packet()
}

func (s *testHysteria2Session) CloseWithError(err error) error {
	s.close(err)
	return nil
}

func newTestHysteria2Session(s *testHysteria2Session) *Hysteria2 {
	return &Hysteria2{
		Base:   NewBase(BaseOption{Name: "test-hy2", Type: C.Hysteria2}),
		option: &Hysteria2Option{},
		client: s,
	}
}

func TestHysteria2IdlePendingDial(t *testing.T) {
	for _, udp := range []bool{false, true} {
		name := "tcp"
		if udp {
			name = "udp"
		}
		t.Run(name, func(t *testing.T) {
			entered := make(chan struct{})
			resume := make(chan struct{})
			wantErr := errors.New("dial failed")
			closed := 0
			s := &testHysteria2Session{
				dial: func() (net.Conn, error) {
					close(entered)
					<-resume
					return nil, wantErr
				},
				packet: func() (net.PacketConn, error) {
					close(entered)
					<-resume
					return nil, wantErr
				},
				close: func(error) { closed++ },
			}
			h := newTestHysteria2Session(s)
			h.CloseIdle(0)
			if closed != 0 {
				t.Fatal("unused client was closed")
			}

			done := make(chan error, 1)
			go func() {
				m := &C.Metadata{DstIP: netip.MustParseAddr("192.0.2.1"), DstPort: 443}
				if udp {
					_, err := h.ListenPacketContext(context.Background(), m)
					done <- err
				} else {
					_, err := h.DialContext(context.Background(), m)
					done <- err
				}
			}()
			<-entered
			h.CloseIdle(0)
			close(resume)
			if err := <-done; !errors.Is(err, wantErr) {
				t.Fatalf("unexpected dial error: %v", err)
			}
			if closed != 0 {
				t.Fatal("idle sweep closed a session during a pending dial")
			}
			h.CloseIdle(time.Hour)
			if closed != 0 {
				t.Fatal("recently used session was closed")
			}
			h.CloseIdle(0)
			h.CloseIdle(0)
			if closed != 1 {
				t.Fatalf("failed dial must release its slot; idle close count = %d", closed)
			}
		})
	}
}

func TestHysteria2IdleActiveConnection(t *testing.T) {
	local, peer := net.Pipe()
	defer peer.Close()
	defer local.Close()
	closed := 0
	h := newTestHysteria2Session(&testHysteria2Session{
		dial: func() (net.Conn, error) { return local, nil },
		close: func(error) { closed++ },
	})
	conn, err := h.DialContext(context.Background(), &C.Metadata{Host: "example.com", DstPort: 443})
	if err != nil {
		t.Fatal(err)
	}
	h.CloseIdle(0)
	if closed != 0 {
		t.Fatal("active connection was closed")
	}
	_ = conn.Close()
	_ = conn.Close()
	h.CloseIdle(0)
	if closed != 1 {
		t.Fatalf("closed connection must release exactly once; close count = %d", closed)
	}
}

func TestHysteria2IdleNilPacketConn(t *testing.T) {
	closed := 0
	h := newTestHysteria2Session(&testHysteria2Session{
		packet: func() (net.PacketConn, error) { return nil, nil },
		close: func(error) { closed++ },
	})
	if _, err := h.ListenPacketContext(context.Background(), &C.Metadata{DstIP: netip.MustParseAddr("192.0.2.1")}); err == nil {
		t.Fatal("nil packet connection must fail")
	}
	h.CloseIdle(0)
	if closed != 1 {
		t.Fatal("nil packet connection did not release its usage slot")
	}
}

func TestHysteria2IdleCloseSerialization(t *testing.T) {
	var h *Hysteria2
	h = newTestHysteria2Session(&testHysteria2Session{
		close: func(err error) {
			if !errors.Is(err, errIdleSession) {
				t.Errorf("unexpected close cause: %v", err)
			}
			if h.usageMu.TryLock() {
				h.usageMu.Unlock()
				t.Error("idle close did not exclude new dial reservations")
			}
		},
	})
	h.beginUse()
	h.release()
	h.CloseIdle(0)
	h.beginUse()
	if h.idleClosed || h.open != 1 {
		t.Fatal("new dial did not reactivate the session")
	}
	h.release()
}
