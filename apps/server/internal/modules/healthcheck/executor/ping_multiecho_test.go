package executor

import (
	"context"
	"fmt"
	"net"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
)

// scriptedConn is an ICMP socket under a test's control: every echo request it is given is answered
// or dropped by the script, and reads block exactly as long as a real socket would — until the next
// scheduled reply or the deadline it was set.
type scriptedConn struct {
	// script says what happens to the nth echo request (nth from 1): how long its reply takes, or
	// that it is never answered.
	script func(nth, seq int) (delay time.Duration, answer bool)

	proto     int
	replyType icmp.Type
	peer      net.Addr
	// replyID, when set, is the ID the reply carries: on a datagram socket the kernel rewrites it, so
	// it is not the ID the echo request went out with.
	replyID int

	mu       sync.Mutex
	sends    int
	seqs     []int
	payloads []int
	pending  []scheduledReply
	deadline time.Time
	closes   int

	closed chan struct{}
	once   sync.Once
}

type scheduledReply struct {
	at     time.Time
	packet []byte
	from   net.Addr
}

func newScriptedConn(v6 bool, peer net.Addr, script func(nth, seq int) (time.Duration, bool)) *scriptedConn {
	_, replyType, proto := echoTypes(v6)
	return &scriptedConn{
		script:    script,
		proto:     proto,
		replyType: replyType,
		peer:      peer,
		closed:    make(chan struct{}),
	}
}

func (c *scriptedConn) WriteTo(b []byte, _ net.Addr) (int, error) {
	request, err := icmp.ParseMessage(c.proto, b)
	if err != nil {
		return 0, err
	}
	echo, ok := request.Body.(*icmp.Echo)
	if !ok {
		return 0, fmt.Errorf("not an echo request")
	}

	c.mu.Lock()
	c.sends++
	nth := c.sends
	c.seqs = append(c.seqs, echo.Seq)
	c.payloads = append(c.payloads, len(echo.Data))
	c.mu.Unlock()

	delay, answer := c.script(nth, echo.Seq)
	if !answer {
		return len(b), nil
	}
	replyID := echo.ID
	if c.replyID != 0 {
		replyID = c.replyID
	}
	reply, err := (&icmp.Message{
		Type: c.replyType,
		Body: &icmp.Echo{ID: replyID, Seq: echo.Seq, Data: echo.Data},
	}).Marshal(nil)
	if err != nil {
		return 0, err
	}

	c.mu.Lock()
	c.pending = append(c.pending, scheduledReply{at: time.Now().Add(delay), packet: reply, from: c.peer})
	c.mu.Unlock()
	return len(b), nil
}

func (c *scriptedConn) ReadFrom(b []byte) (int, net.Addr, error) {
	for {
		c.mu.Lock()
		deadline := c.deadline
		next := -1
		for i := range c.pending {
			if next < 0 || c.pending[i].at.Before(c.pending[next].at) {
				next = i
			}
		}
		c.mu.Unlock()

		now := time.Now()
		if next >= 0 && !c.pending[next].at.After(now) {
			c.mu.Lock()
			reply := c.pending[next]
			c.pending = append(c.pending[:next], c.pending[next+1:]...)
			c.mu.Unlock()
			return copy(b, reply.packet), reply.from, nil
		}

		// Wait for the next reply, the deadline or the socket being closed, whichever comes first
		wait := deadline
		if next >= 0 && (wait.IsZero() || c.pending[next].at.Before(wait)) {
			wait = c.pending[next].at
		}
		if wait.IsZero() {
			wait = now.Add(time.Hour)
		}
		timer := time.NewTimer(wait.Sub(now))
		select {
		case <-timer.C:
		case <-c.closed:
			timer.Stop()
			return 0, nil, net.ErrClosed
		}
		if !deadline.IsZero() && !time.Now().Before(deadline) {
			return 0, nil, os.ErrDeadlineExceeded
		}
	}
}

func (c *scriptedConn) SetReadDeadline(t time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.deadline = t
	return nil
}

func (c *scriptedConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closes++
	return nil
}

func (c *scriptedConn) counts() (sends int, closes int, seqs []int, payloads []int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sends, c.closes, append([]int(nil), c.seqs...), append([]int(nil), c.payloads...)
}

func alwaysAnswered(delay time.Duration) func(int, int) (time.Duration, bool) {
	return func(int, int) (time.Duration, bool) { return delay, true }
}

// answeredAfter says that the nth echo attempt and later ones are answered.
func answeredAfter(n int, delay time.Duration) func(int, int) (time.Duration, bool) {
	return func(nth, _ int) (time.Duration, bool) {
		if nth < n {
			return 0, false
		}
		return delay, true
	}
}

func neverAnswered() func(int, int) (time.Duration, bool) {
	return func(int, int) (time.Duration, bool) { return 0, false }
}

func testPeer(v6 bool) net.Addr {
	if v6 {
		return &net.IPAddr{IP: net.ParseIP("2001:db8::1")}
	}
	return &net.IPAddr{IP: net.ParseIP("192.0.2.1")}
}

// runExchange is one echo exchange on a scripted socket, with an interval and window short enough to
// keep the suite quick.
func runExchange(t *testing.T, v6 bool, interval, window time.Duration, needed int, script func(int, int) (time.Duration, bool)) (int, time.Duration, error, *scriptedConn) {
	t.Helper()
	peer := testPeer(v6)
	conn := newScriptedConn(v6, peer, script)
	req := &icmp.Echo{ID: 7, Seq: 1, Data: make([]byte, 20)}
	replies, rtt, err := exchangeEchoes(context.Background(), conn, peer, req, v6, true, needed, interval, time.Now().Add(window))
	return replies, rtt, err, conn
}

func TestExchangeEchoes_FirstEchoAnswered(t *testing.T) {
	start := time.Now()
	replies, rtt, err, conn := runExchange(t, false, 20*time.Millisecond, 200*time.Millisecond, 1, alwaysAnswered(5*time.Millisecond))

	require.NoError(t, err)
	assert.Equal(t, 1, replies)
	assert.GreaterOrEqual(t, rtt, 5*time.Millisecond)
	assert.Less(t, rtt, 100*time.Millisecond)
	// One echo was enough: the check does not wait out the timeout when the host answers
	assert.Less(t, time.Since(start), 100*time.Millisecond)

	sends, _, _, payloads := conn.counts()
	assert.Equal(t, 1, sends)
	assert.Equal(t, []int{20}, payloads, "the echo carries the configured payload size")
}

func TestExchangeEchoes_FirstEchoLostThenAnswered(t *testing.T) {
	replies, rtt, err, conn := runExchange(t, false, 20*time.Millisecond, 500*time.Millisecond, 1, answeredAfter(2, time.Millisecond))

	require.NoError(t, err)
	assert.Equal(t, 1, replies)
	assert.Positive(t, rtt)
	// The round trip belongs to the echo that was answered, not to the first one sent
	assert.Less(t, rtt, 200*time.Millisecond)

	sends, _, seqs, _ := conn.counts()
	assert.Equal(t, 2, sends, "the lost echo is retried on the next interval")
	assert.Len(t, uniqueInts(seqs), 2, "every echo carries its own sequence number")
}

func TestExchangeEchoes_PartialLossStillUp(t *testing.T) {
	// The host answers only every fourth echo, as a lossy link does
	lossy := func(nth, _ int) (time.Duration, bool) { return time.Millisecond, nth%4 == 0 }
	replies, _, err, conn := runExchange(t, false, 10*time.Millisecond, 500*time.Millisecond, 1, lossy)

	require.NoError(t, err)
	assert.Equal(t, 1, replies)
	sends, _, _, _ := conn.counts()
	assert.Equal(t, 4, sends, "three lost echoes before the first answer")
}

func TestExchangeEchoes_AllEchoesLost(t *testing.T) {
	replies, rtt, err, conn := runExchange(t, false, 20*time.Millisecond, 80*time.Millisecond, 1, neverAnswered())

	assert.ErrorIs(t, err, os.ErrDeadlineExceeded)
	assert.Zero(t, replies)
	assert.Zero(t, rtt)
	sends, _, _, _ := conn.counts()
	assert.GreaterOrEqual(t, sends, 3, "echoes keep going out until the deadline")
	assert.LessOrEqual(t, sends, 6, "and stop there")
}

func TestExchangeEchoes_HighRoundTripInsideTheTimeout(t *testing.T) {
	replies, rtt, err, _ := runExchange(t, false, 20*time.Millisecond, 500*time.Millisecond, 1, alwaysAnswered(60*time.Millisecond))

	require.NoError(t, err)
	assert.Equal(t, 1, replies)
	assert.GreaterOrEqual(t, rtt, 60*time.Millisecond)
}

func TestExchangeEchoes_StopsAtTheDeadline(t *testing.T) {
	start := time.Now()
	window := 60 * time.Millisecond
	_, _, err, conn := runExchange(t, false, 15*time.Millisecond, window, 1, neverAnswered())
	elapsed := time.Since(start)

	assert.ErrorIs(t, err, os.ErrDeadlineExceeded)
	assert.Less(t, elapsed, window+100*time.Millisecond, "the exchange ends with the deadline, not later")
	sends, _, _, _ := conn.counts()
	assert.LessOrEqual(t, sends, int(window/(15*time.Millisecond))+1, "the number of echoes is bounded by the deadline")
}

func TestExchangeEchoes_OneReplyIsUpEvenWhenMoreWereAskedFor(t *testing.T) {
	// Kuma's ping reports a host as alive when any probe was answered, whatever packet count it was
	// asked for: a reply short of the count is still up
	onlyFirst := func(nth, _ int) (time.Duration, bool) { return time.Millisecond, nth == 1 }
	replies, _, err, _ := runExchange(t, false, 20*time.Millisecond, 60*time.Millisecond, 2, onlyFirst)

	require.NoError(t, err)
	assert.Equal(t, 1, replies)
}

func TestExchangeEchoes_StopsOnceEnoughRepliesArrived(t *testing.T) {
	replies, _, err, conn := runExchange(t, false, 10*time.Millisecond, 500*time.Millisecond, 2, alwaysAnswered(time.Millisecond))

	require.NoError(t, err)
	assert.Equal(t, 2, replies)
	sends, _, _, _ := conn.counts()
	assert.Equal(t, 2, sends)
}

func TestExchangeEchoes_CancellationEndsTheExchange(t *testing.T) {
	conn := newScriptedConn(false, testPeer(false), neverAnswered())
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel)
	defer cancel()

	start := time.Now()
	replies, _, err := exchangeEchoes(ctx, conn, conn.peer, &icmp.Echo{ID: 7, Seq: 1, Data: make([]byte, 8)}, false, true, 1, 10*time.Millisecond, time.Now().Add(10*time.Second))

	assert.Error(t, err)
	assert.Zero(t, replies)
	assert.Less(t, time.Since(start), time.Second, "cancellation does not wait for the deadline")
}

func TestExchangeEchoes_IgnoresRepliesThatAreNotItsOwn(t *testing.T) {
	dst := testPeer(false).(*net.IPAddr)
	other := &net.IPAddr{IP: net.ParseIP("192.0.2.2")}
	req := &icmp.Echo{ID: 7, Seq: 42, Data: make([]byte, 8)}

	conn := newScriptedConn(false, dst, neverAnswered())
	conn.pending = []scheduledReply{
		{at: time.Now(), packet: echoBytes(t, ipv4.ICMPTypeEcho, 7, 42), from: dst},        // our own request, looped back
		{at: time.Now(), packet: echoBytes(t, ipv4.ICMPTypeEchoReply, 7, 41), from: dst},   // another request
		{at: time.Now(), packet: echoBytes(t, ipv4.ICMPTypeEchoReply, 8, 42), from: dst},   // another process
		{at: time.Now(), packet: echoBytes(t, ipv4.ICMPTypeEchoReply, 7, 42), from: other}, // another host
		{at: time.Now(), packet: []byte{0x00}, from: dst},                                  // not ICMP
	}
	replies, _, err := exchangeEchoes(context.Background(), conn, dst, req, false, true, 1, 5*time.Millisecond, time.Now().Add(40*time.Millisecond))
	assert.ErrorIs(t, err, os.ErrDeadlineExceeded, "none of those is the reply to our echo")
	assert.Zero(t, replies)

	// The kernel rewrites the ID of a datagram socket, so only the sequence number is checked there
	rewritten := newScriptedConn(false, dst, alwaysAnswered(time.Millisecond))
	rewritten.replyID = 31337
	replies, _, err = exchangeEchoes(context.Background(), rewritten, dst, req, false, false, 1, 5*time.Millisecond, time.Now().Add(200*time.Millisecond))
	require.NoError(t, err)
	assert.Equal(t, 1, replies)

	// Where the ID does count, a reply carrying another one is not the answer to our echo
	conn = newScriptedConn(false, dst, alwaysAnswered(time.Millisecond))
	conn.replyID = 31337
	replies, _, err = exchangeEchoes(context.Background(), conn, dst, req, false, true, 1, 5*time.Millisecond, time.Now().Add(40*time.Millisecond))
	assert.ErrorIs(t, err, os.ErrDeadlineExceeded)
	assert.Zero(t, replies)
}

func TestExchangeEchoes_IPv6(t *testing.T) {
	replies, _, err, _ := runExchange(t, true, 20*time.Millisecond, 200*time.Millisecond, 1, alwaysAnswered(time.Millisecond))

	require.NoError(t, err)
	assert.Equal(t, 1, replies)
}

func TestExchangeEchoes_LeavesNoGoroutinesBehind(t *testing.T) {
	// Nothing in the check may start a goroutine that outlives it, and every socket it opens has to
	// be closed again
	runtime.GC()
	before := runtime.NumGoroutine()

	conns := make([]*scriptedConn, 0, 25)
	p := NewPingExecutor(zap.NewNop().Sugar())
	p.echoInterval = 5 * time.Millisecond
	p.listen = func(bool) (packetConn, bool, error) {
		script := neverAnswered()
		if len(conns)%2 == 1 {
			script = answeredAfter(2, time.Millisecond)
		}
		conn := newScriptedConn(false, testPeer(false), script)
		conns = append(conns, conn)
		return conn, true, nil
	}

	for i := 0; i < 25; i++ {
		up, _, _ := p.tryNativePing(context.Background(), "192.0.2.1", 20, 20*time.Millisecond)
		assert.Equal(t, i%2 == 1, up)
	}

	require.Len(t, conns, 25)
	for _, conn := range conns {
		sends, closes, _, _ := conn.counts()
		assert.Positive(t, sends)
		// The check closes its socket on the way out, and the context watchdog may close it as well
		// when the deadline was reached: either way it is closed, and never left open
		assert.GreaterOrEqual(t, closes, 1, "each check closes its own socket")
		assert.LessOrEqual(t, closes, 2)
	}

	runtime.GC()
	assert.LessOrEqual(t, runtime.NumGoroutine(), before+2)
}

func TestExchangeEchoes_EchoIntervalIsUsed(t *testing.T) {
	// A shorter interval sends more echoes into the same window, which is what sets the retry pace
	_, _, _, slow := runExchange(t, false, 40*time.Millisecond, 150*time.Millisecond, 1, neverAnswered())
	_, _, _, fast := runExchange(t, false, 10*time.Millisecond, 150*time.Millisecond, 1, neverAnswered())

	slowSends, _, _, _ := slow.counts()
	fastSends, _, _, _ := fast.counts()
	assert.Greater(t, fastSends, slowSends)
}

func TestTryNativePing_MultiEchoEndToEnd(t *testing.T) {
	// The executor path, with the socket under test control: a host that answers the third echo is up
	conn := newScriptedConn(false, testPeer(false), answeredAfter(3, time.Millisecond))
	p := NewPingExecutor(zap.NewNop().Sugar())
	p.listen = func(bool) (packetConn, bool, error) { return conn, true, nil }
	p.echoInterval = 10 * time.Millisecond

	ok, rtt, err := p.tryNativePing(context.Background(), "192.0.2.1", 20, 300*time.Millisecond)

	require.NoError(t, err)
	assert.True(t, ok)
	assert.Positive(t, rtt)
	sends, closes, _, _ := conn.counts()
	assert.Equal(t, 3, sends, "the check keeps sending until an echo is answered")
	assert.Equal(t, 1, closes)
}

func TestTryNativePing_AllEchoesLostIsDown(t *testing.T) {
	conn := newScriptedConn(false, testPeer(false), neverAnswered())
	p := NewPingExecutor(zap.NewNop().Sugar())
	p.listen = func(bool) (packetConn, bool, error) { return conn, true, nil }
	p.echoInterval = 10 * time.Millisecond

	ok, _, err := p.tryNativePing(context.Background(), "192.0.2.1", 20, 60*time.Millisecond)

	assert.False(t, ok)
	assert.ErrorContains(t, err, "no reply from 192.0.2.1")
	sends, _, _, _ := conn.counts()
	assert.GreaterOrEqual(t, sends, 3)
}

func TestTryNativePing_NoICMPSocketIsReported(t *testing.T) {
	p := NewPingExecutor(zap.NewNop().Sugar())
	p.listen = func(bool) (packetConn, bool, error) { return nil, false, errNoICMPSocket }

	_, _, err := p.tryNativePing(context.Background(), "192.0.2.1", 20, time.Second)

	assert.ErrorIs(t, err, errNoICMPSocket, "the caller falls back to the system ping")
}

// countingConn wraps a real socket and counts the echoes that go out on it.
type countingConn struct {
	packetConn

	mu    sync.Mutex
	sends int
}

func (c *countingConn) WriteTo(b []byte, dst net.Addr) (int, error) {
	c.mu.Lock()
	c.sends++
	c.mu.Unlock()
	return c.packetConn.WriteTo(b, dst)
}

func (c *countingConn) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sends
}

func TestTryNativePing_RepeatedEchoesOnARealSocket(t *testing.T) {
	// The native path on a real ICMP socket: against a blackhole address (TEST-NET-1, which is never
	// routed) more than one echo has to go out before the check gives up, and against a host that
	// answers the first one, exactly one
	var conns []*countingConn
	p := NewPingExecutor(zap.NewNop().Sugar())
	p.echoInterval = 150 * time.Millisecond
	p.listen = func(v6 bool) (packetConn, bool, error) {
		conn, dgram, err := listenICMP(v6)
		if err != nil {
			return nil, false, err
		}
		wrapped := &countingConn{packetConn: conn}
		conns = append(conns, wrapped)
		return wrapped, dgram, nil
	}

	up, _, err := p.tryNativePing(context.Background(), "192.0.2.1", 20, 700*time.Millisecond)
	if err != nil && strings.Contains(err.Error(), "operation not permitted") {
		t.Skipf("no permission for an ICMP socket on this host: %v", err)
	}
	assert.False(t, up)
	assert.ErrorContains(t, err, "no reply from 192.0.2.1")
	require.Len(t, conns, 1)
	assert.GreaterOrEqual(t, conns[0].count(), 3, "a lost echo is followed by more of them until the timeout")

	up, rtt, err := p.tryNativePing(context.Background(), "127.0.0.1", 20, 700*time.Millisecond)
	require.NoError(t, err)
	assert.True(t, up)
	assert.Positive(t, rtt)
	require.Len(t, conns, 2)
	assert.Equal(t, 1, conns[1].count(), "an answered echo ends the check at once")
}

func echoBytes(t *testing.T, typ icmp.Type, id, seq int) []byte {
	t.Helper()
	b, err := (&icmp.Message{Type: typ, Body: &icmp.Echo{ID: id, Seq: seq, Data: []byte("Peekaping")}}).Marshal(nil)
	require.NoError(t, err)
	return b
}

func uniqueInts(in []int) []int {
	seen := map[int]bool{}
	var out []int
	for _, v := range in {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}
