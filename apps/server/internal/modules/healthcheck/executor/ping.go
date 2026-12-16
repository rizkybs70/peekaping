package executor

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"peekaping/internal/modules/shared"
	"peekaping/internal/netguard"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"go.uber.org/zap"
	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
)

const (
	protocolICMP     = 1
	protocolIPv6ICMP = 58
)

// errNoICMPSocket means neither an unprivileged nor a raw ICMP socket could be opened.
var errNoICMPSocket = errors.New("cannot open an ICMP socket")

// Raw ICMP sockets receive every ICMP packet on the host, so each echo request
// carries this process's ID and its own sequence number to tell replies apart.
var (
	echoID  = rand.IntN(0xffff) + 1
	echoSeq atomic.Uint32
)

// packetConn is the part of *icmp.PacketConn that an echo exchange uses.
type packetConn interface {
	ReadFrom(b []byte) (int, net.Addr, error)
	WriteTo(b []byte, dst net.Addr) (int, error)
	SetReadDeadline(t time.Time) error
	Close() error
}

// echoesNeeded is how many replies make a check successful. Kuma hands its monitor's ping_count to
// the ping command as -c, which counts the probes that have to be answered rather than the packets
// sent, and every ping monitor it runs here has that at 1: the first reply wins.
const echoesNeeded = 1

// echoIntervalDefault is how often an unanswered check sends another echo. It is the ping command's
// own default interval, which is the pace Kuma's ping runs at.
const echoIntervalDefault = time.Second

type PingConfig struct {
	Host       string `json:"host" validate:"required" example:"example.com"`
	PacketSize int    `json:"packet_size" validate:"min=0,max=65507" example:"32"`
}

type PingExecutor struct {
	guarded
	logger *zap.SugaredLogger

	// listen opens the socket an echo exchange runs on. It is a field so a test can hand over one of
	// its own.
	listen func(v6 bool) (packetConn, bool, error)
	// echoInterval is how often an unanswered check sends another echo; zero means the ping command's
	// own interval.
	echoInterval time.Duration
}

func NewPingExecutor(logger *zap.SugaredLogger) *PingExecutor {
	return &PingExecutor{
		logger: logger,
		listen: func(v6 bool) (packetConn, bool, error) {
			conn, dgram, err := listenICMP(v6)
			if err != nil {
				return nil, false, err
			}
			return conn, dgram, nil
		},
	}
}

func (s *PingExecutor) Unmarshal(configJSON string) (any, error) {
	return GenericUnmarshal[PingConfig](configJSON)
}

func (s *PingExecutor) Validate(configJSON string) error {
	cfg, err := s.Unmarshal(configJSON)
	if err != nil {
		return err
	}
	return GenericValidator(cfg.(*PingConfig))
}

// Targets lists the host a ping check sends to
func (s *PingExecutor) Targets(configJSON string) ([]string, error) {
	cfg, err := GenericUnmarshal[PingConfig](configJSON)
	if err != nil {
		return nil, err
	}
	return []string{cfg.Host}, nil
}

// guardedHost checks the address a ping would send to, when the guard is on, and returns the host
// to use. An echo request is not a dial the guard can see, so the name is resolved here and the
// checks go to the address that was checked, as a literal: resolving it again could give another.
// With the guard off the host is returned as it is.
func (p *PingExecutor) guardedHost(ctx context.Context, host string) (string, error) {
	if !p.guard.Enabled() {
		return host, nil
	}
	addrs, err := p.guard.ResolveAndCheck(ctx, host)
	if errors.Is(err, netguard.ErrBlocked) {
		return "", err
	}
	if err != nil {
		return "", fmt.Errorf("failed to resolve host: %v", err)
	}
	return preferIPv4(addrs).String(), nil
}

// preferIPv4 picks the address to ping from a resolved list that is not empty
func preferIPv4(addrs []netip.Addr) netip.Addr {
	for _, addr := range addrs {
		if addr.Unmap().Is4() {
			return addr.Unmap()
		}
	}
	return addrs[0]
}

func (p *PingExecutor) Execute(ctx context.Context, m *Monitor, proxyModel *Proxy) *Result {
	cfgAny, err := p.Unmarshal(m.Config)
	if err != nil {
		return DownResult(err, time.Now(), time.Now())
	}
	cfg := cfgAny.(*PingConfig)

	// Set default packet size if not provided
	if cfg.PacketSize == 0 {
		cfg.PacketSize = 32
	}

	startTime := time.Now()
	timeout := time.Duration(m.Timeout) * time.Second
	pingCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	host, err := p.guardedHost(pingCtx, cfg.Host)
	if err != nil {
		p.logger.Infof("Ping failed: %s, %s", m.Name, err.Error())
		return &Result{
			Status:    shared.MonitorStatusDown,
			Message:   fmt.Sprintf("Ping failed: %v", err),
			StartTime: startTime,
			EndTime:   time.Now(),
		}
	}

	// The system ping command is only a fallback for hosts where no ICMP socket
	// can be opened. A timeout from the native ping is a real result.
	success, rtt, err := p.tryNativePing(pingCtx, host, cfg.PacketSize, timeout)
	if errors.Is(err, errNoICMPSocket) {
		p.logger.Debugf("Ping failed: %s, %s, %s", m.Name, err.Error(), "trying system ping")
		nativeErr := err
		startTime = time.Now() // reset start time
		success, rtt, err = p.trySystemPing(pingCtx, host, cfg.PacketSize, timeout)
		switch {
		case errors.Is(err, exec.ErrNotFound):
			err = nativeErr
		case err != nil:
			err = fmt.Errorf("%w (system ping: %v)", nativeErr, err)
		}
	}

	endTime := time.Now()

	if err != nil {
		p.logger.Infof("Ping failed: %s, %s", m.Name, err.Error())
		return &Result{
			Status:    shared.MonitorStatusDown,
			Message:   fmt.Sprintf("Ping failed: %v", err),
			StartTime: startTime,
			EndTime:   endTime,
		}
	}

	if !success {
		return &Result{
			Status:    shared.MonitorStatusDown,
			Message:   "Ping failed: no response received",
			StartTime: startTime,
			EndTime:   endTime,
		}
	}

	p.logger.Infof("Ping successful: %s, RTT: %v", m.Name, rtt)

	// The response time is the echo's round trip, not the whole check with its name lookup and socket
	// setup. With the system ping it is the time the command printed, or how long it ran when the
	// output has no time to read.
	return &Result{
		Status:       shared.MonitorStatusUp,
		Message:      fmt.Sprintf("Ping successful, RTT: %v", rtt),
		StartTime:    startTime,
		EndTime:      endTime,
		ResponseTime: rtt,
	}
}

// tryNativePing resolves host and runs one check's echoes on an ICMP socket: an echo request goes
// out every interval until enough of them are answered or the timeout runs out, as the ping command
// Kuma runs does. All of that has to fit in the timeout or the context deadline, whichever comes
// first.
func (p *PingExecutor) tryNativePing(ctx context.Context, host string, packetSize int, timeout time.Duration) (bool, time.Duration, error) {
	start := time.Now()
	deadline := pingDeadline(ctx, start, timeout)
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()

	dst, err := resolvePingTarget(ctx, host)
	if err != nil {
		return false, 0, err
	}
	v6 := dst.IP.To4() == nil

	conn, dgram, err := p.listen(v6)
	if err != nil {
		return false, 0, err
	}
	if conn == nil {
		return false, 0, errNoICMPSocket
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()

	// packetSize represents the data payload size (like ping -s flag)
	data := make([]byte, max(packetSize, 0))
	copy(data, []byte("Peekaping"))
	req := &icmp.Echo{ID: echoID, Data: data}

	var target net.Addr = dst
	if dgram {
		target = &net.UDPAddr{IP: dst.IP, Zone: dst.Zone}
	}
	// On Linux the kernel rewrites the ID of datagram ICMP sockets and only
	// delivers replies that carry it, so the reply's ID won't match ours.
	checkID := !dgram || runtime.GOOS != "linux"

	p.logger.Debugf("Native ping: host=%s, ip=%s, dgram=%t, dataSize=%d, totalPacketSize=%d, interval=%v", host, dst, dgram, len(data), len(data)+8, p.echoIntervalOrDefault())

	replies, rtt, err := exchangeEchoes(ctx, conn, target, req, v6, checkID, echoesNeeded, p.echoIntervalOrDefault(), deadline)
	if err != nil {
		p.logger.Debugf("Native ping: host=%s, echoes=%d, %v", host, replies, err)
	}
	return echoOutcome(ctx, dst, rtt, err, start, deadline)
}

// echoIntervalOrDefault is how often this executor sends an echo while it waits for a reply
func (p *PingExecutor) echoIntervalOrDefault() time.Duration {
	if p.echoInterval <= 0 {
		return echoIntervalDefault
	}
	return p.echoInterval
}

// pingDeadline is when a ping that starts now has to be answered by: the timeout from start, or
// the context's deadline when that is sooner.
func pingDeadline(ctx context.Context, start time.Time, timeout time.Duration) time.Time {
	deadline := start.Add(timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	return deadline
}

// echoOutcome is the result of a native ping from how the echo exchange went
func echoOutcome(ctx context.Context, dst *net.IPAddr, rtt time.Duration, err error, start, deadline time.Time) (bool, time.Duration, error) {
	switch {
	case err == nil:
		return true, rtt, nil
	// The context expires together with the socket deadline, so either one
	// means the host didn't answer in time.
	case errors.Is(err, os.ErrDeadlineExceeded), errors.Is(ctx.Err(), context.DeadlineExceeded):
		return false, 0, fmt.Errorf("no reply from %s within %v", dst, max(deadline.Sub(start), 0).Round(100*time.Millisecond))
	case ctx.Err() != nil:
		return false, 0, fmt.Errorf("no reply from %s: %v", dst, ctx.Err())
	default:
		return false, 0, err
	}
}

// resolvePingTarget resolves host to the address to ping, preferring IPv4.
func resolvePingTarget(ctx context.Context, host string) (*net.IPAddr, error) {
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve host: %v", err)
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("failed to resolve host: no addresses for %s", host)
	}
	for _, addr := range addrs {
		if addr.IP.To4() != nil {
			return &addr, nil
		}
	}
	return &addrs[0], nil
}

// listenICMP opens an unprivileged datagram ICMP socket, which Linux allows
// for groups in the net.ipv4.ping_group_range sysctl. Failing that, it opens
// a raw ICMP socket, which needs root with the NET_RAW capability.
func listenICMP(v6 bool) (*icmp.PacketConn, bool, error) {
	dgramNetwork, rawNetwork, address := "udp4", "ip4:icmp", "0.0.0.0"
	if v6 {
		dgramNetwork, rawNetwork, address = "udp6", "ip6:ipv6-icmp", "::"
	}

	conn, dgramErr := icmp.ListenPacket(dgramNetwork, address)
	if dgramErr == nil {
		return conn, true, nil
	}
	conn, rawErr := icmp.ListenPacket(rawNetwork, address)
	if rawErr == nil {
		return conn, false, nil
	}
	err := fmt.Errorf("%w: %s: %v, %v", errNoICMPSocket, dgramNetwork, dgramErr, rawErr)
	if errors.Is(rawErr, os.ErrPermission) {
		err = fmt.Errorf("%w; allow unprivileged ICMP with the net.ipv4.ping_group_range sysctl, or run Peekaping as root with the NET_RAW capability", err)
	}
	return nil, false, err
}

// exchangeEchoes runs one check's echoes the way the ping command Kuma runs does: `ping -c <needed>
// -w <deadline>`, where -c counts the probes that have to be answered, not the packets that are
// sent. An echo request goes out every interval until enough replies have come back, the deadline
// passes, or the socket fails, and the round trip is the one of the first answered echo, which is
// the time Kuma reports. Sends are paced by the interval and stop with the deadline, so the
// exchange cannot outlast the check.
func exchangeEchoes(ctx context.Context, conn packetConn, dst net.Addr, req *icmp.Echo, v6, checkID bool, needed int, interval time.Duration, deadline time.Time) (int, time.Duration, error) {
	requestType, replyType, proto := echoTypes(v6)
	if interval <= 0 {
		interval = echoIntervalDefault
	}
	if needed < 1 {
		needed = 1
	}

	buf := make([]byte, max(1500, len(req.Data)+60))
	sentAt := make(map[int]time.Time, 4)
	replies, first := 0, time.Duration(0)
	next := time.Now()

	for {
		now := time.Now()
		if !now.Before(deadline) {
			// Kuma's ping reports a host as alive when any probe was answered, whatever the packet
			// count it was asked for, so one reply is enough at the deadline
			if replies > 0 {
				return replies, first, nil
			}
			return replies, first, os.ErrDeadlineExceeded
		}

		if !now.Before(next) {
			seq := int(uint16(echoSeq.Add(1)))
			msg, err := (&icmp.Message{Type: requestType, Body: &icmp.Echo{ID: req.ID, Seq: seq, Data: req.Data}}).Marshal(nil)
			if err != nil {
				return replies, first, fmt.Errorf("failed to marshal ICMP message: %v", err)
			}
			if _, err := conn.WriteTo(msg, dst); err != nil {
				return replies, first, fmt.Errorf("failed to send ICMP packet: %v", err)
			}
			sentAt[seq] = time.Now()
			next = now.Add(interval)
		}

		// Wait for a reply until the sooner of the next echo and the check deadline, so a lost echo
		// is followed by another one instead of by silence.
		waitUntil := next
		if waitUntil.After(deadline) {
			waitUntil = deadline
		}
		if err := conn.SetReadDeadline(waitUntil); err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return replies, first, ctxErr
			}
			return replies, first, fmt.Errorf("failed to set ICMP socket deadline: %v", err)
		}

		n, peer, err := conn.ReadFrom(buf)
		switch {
		case err == nil:
		case ctx.Err() != nil:
			return replies, first, ctx.Err()
		case errors.Is(err, os.ErrDeadlineExceeded):
			if time.Now().Before(deadline) {
				continue
			}
			if replies > 0 {
				return replies, first, nil
			}
			return replies, first, os.ErrDeadlineExceeded
		default:
			return replies, first, err
		}

		echo, ok := parseEchoReply(proto, replyType, buf[:n])
		if !ok {
			continue
		}
		sent, ours := sentAt[echo.Seq]
		if !ours || (checkID && echo.ID != req.ID) || !sameIP(peer, dst) {
			continue
		}
		delete(sentAt, echo.Seq)
		replies++
		if replies == 1 {
			first = time.Since(sent)
		}
		if replies >= needed {
			return replies, first, nil
		}
	}
}

// echoTypes is the ICMP types of an echo request and its reply, and the protocol number of the
// messages, for IPv4 or IPv6
func echoTypes(v6 bool) (requestType, replyType icmp.Type, proto int) {
	if v6 {
		return ipv6.ICMPTypeEchoRequest, ipv6.ICMPTypeEchoReply, protocolIPv6ICMP
	}
	return ipv4.ICMPTypeEcho, ipv4.ICMPTypeEchoReply, protocolICMP
}

// parseEchoReply parses the packet as an echo reply of the given type. It reports false for any
// other packet.
func parseEchoReply(proto int, replyType icmp.Type, packet []byte) (*icmp.Echo, bool) {
	reply, err := icmp.ParseMessage(proto, packet)
	if err != nil || reply.Type != replyType {
		return nil, false
	}
	echo, ok := reply.Body.(*icmp.Echo)
	return echo, ok
}

// sameIP reports whether two addresses hold the same IP
func sameIP(a, b net.Addr) bool {
	ipA, ipB := addrIP(a), addrIP(b)
	return ipA != nil && ipA.Equal(ipB)
}

func addrIP(addr net.Addr) net.IP {
	switch addr := addr.(type) {
	case *net.IPAddr:
		return addr.IP
	case *net.UDPAddr:
		return addr.IP
	}
	return nil
}

// trySystemPing falls back to using the system ping command
func (p *PingExecutor) trySystemPing(ctx context.Context, host string, packetSize int, timeout time.Duration) (bool, time.Duration, error) {
	p.logger.Debugf("System ping: host=%s, dataSize=%d, totalPacketSize=%d", host, packetSize, packetSize+8)

	cmd := exec.CommandContext(ctx, "ping", systemPingArgs(runtime.GOOS, host, packetSize, timeout)...)

	start := time.Now()
	output, err := cmd.Output()
	rtt := time.Since(start)

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		// ping exits non-zero both when no reply arrives and when it can't
		// run; only the second writes to stderr.
		if stderr := strings.TrimSpace(string(exitErr.Stderr)); stderr != "" {
			return false, 0, fmt.Errorf("ping command failed: %v: %s", err, stderr)
		}
		return false, rtt, nil
	}
	if err != nil {
		return false, 0, fmt.Errorf("ping command failed: %w", err)
	}

	if echoRTT, ok := parseSystemPingRTT(output); ok {
		rtt = echoRTT
	}
	success, err := readPingOutput(string(output))
	return success, rtt, err
}

// systemPingTime matches the round trip on a reply line of the ping command: "time=12.3 ms" from
// Linux, BusyBox and macOS, "time=12ms" or "time<1ms" from Windows. The summary line of Linux has
// "time 0ms", the time the whole command took, which it doesn't match.
var systemPingTime = regexp.MustCompile(`(?:^|\s)time[=<](\d+(?:\.\d+)?) ?ms\b`)

// parseSystemPingRTT reads the round trip of the first reply from the output of the ping command.
// "time<1ms" is read as 1ms, its bound. It reports false when the output has no time it can read,
// as in a localized Windows ping.
func parseSystemPingRTT(output []byte) (time.Duration, bool) {
	match := systemPingTime.FindSubmatch(output)
	if match == nil {
		return 0, false
	}
	rtt, err := time.ParseDuration(string(match[1]) + "ms")
	if err != nil {
		return 0, false
	}
	return rtt, true
}

// systemPingArgs is the arguments of the ping command on the operating system: one packet of the
// given data size, answered within the timeout (which Windows and macOS give in milliseconds, and
// other systems in seconds)
func systemPingArgs(goos, host string, packetSize int, timeout time.Duration) []string {
	switch goos {
	case "windows":
		return []string{"-n", "1", "-l", strconv.Itoa(packetSize), "-w", strconv.Itoa(int(timeout.Milliseconds())), host}
	case "darwin":
		return []string{"-c", "1", "-s", strconv.Itoa(packetSize), "-W", strconv.Itoa(int(timeout.Milliseconds())), host}
	default: // linux and others
		return []string{"-c", "1", "-s", strconv.Itoa(packetSize), "-W", strconv.Itoa(int(timeout.Seconds())), host}
	}
}

var (
	pingFailureMarkers = []string{"100% packet loss", "100% loss", "Request timed out", "Destination host unreachable"}
	pingSuccessMarkers = []string{"bytes from", "Reply from"}
)

// containsAny reports whether s contains any of the substrings
func containsAny(s string, substrs []string) bool {
	for _, substr := range substrs {
		if strings.Contains(s, substr) {
			return true
		}
	}
	return false
}

// readPingOutput says from the output of the ping command whether the host replied
func readPingOutput(outputStr string) (bool, error) {
	// Check if ping was successful based on output
	if containsAny(outputStr, pingFailureMarkers) {
		return false, nil
	}

	// Look for success indicators
	if containsAny(outputStr, pingSuccessMarkers) ||
		(strings.Contains(outputStr, "packets transmitted") && !strings.Contains(outputStr, "100% packet loss")) {
		return true, nil
	}

	// If we can't determine from output, assume failure
	return false, fmt.Errorf("unable to determine ping result from output: %s", outputStr)
}
