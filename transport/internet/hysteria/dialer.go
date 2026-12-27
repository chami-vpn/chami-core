package hysteria

import (
	"context"
	gotls "crypto/tls"
	"net/http"
	"net/url"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/apernet/quic-go"
	"github.com/apernet/quic-go/http3"
	xctx "github.com/xtls/xray-core/common/ctx"
	"github.com/xtls/xray-core/common/errors"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/transport/internet"
	"github.com/xtls/xray-core/transport/internet/hysteria/congestion"
	"github.com/xtls/xray-core/transport/internet/hysteria/congestion/bbr"
	"github.com/xtls/xray-core/transport/internet/stat"
	"github.com/xtls/xray-core/transport/internet/tls"
)

type client struct {
	lock        chan struct{}
	forced      bool
	dest        net.Destination
	config      *Config
	tlsSettings *tls.Config
	tlsConfig   *gotls.Config
	finalMask   internet.FinalMask
	quicParams  *internet.QuicParams

	current, draining *clientSession
}

// A session owns all resources for one authenticated QUIC connection.
// Only the current session accepts new streams.
type clientSession struct {
	stalled atomic.Bool
	streams atomic.Int64
	conn    *quic.Conn
	tr      *quic.Transport
	pktConn net.PacketConn
	udpSM   *udpSessionManager
}

func (c *clientSession) status() status {
	if c == nil {
		return StatusNull
	}
	select {
	case <-c.conn.Context().Done():
		return StatusInactive
	default:
		return StatusActive
	}
}

func (c *clientSession) close() {
	c.conn.CloseWithError(closeErrCodeOK, "")
	c.pktConn.Close()
	c.tr.Close()
}

func (c *clientSession) idle() bool {
	if c.streams.Load() != 0 {
		return false
	}
	c.udpSM.RLock()
	defer c.udpSM.RUnlock()
	return len(c.udpSM.m) == 0
}

func (c *client) buildTLSConfig() *gotls.Config {
	if c.tlsSettings != nil {
		return c.tlsSettings.GetTLSConfig(tls.WithDestination(c.dest))
	}
	if c.tlsConfig != nil {
		return c.tlsConfig.Clone()
	}
	return nil
}

func (c *client) dial(ctx context.Context) error {
	// The lock and ctx.Done can both be ready. Check again under the
	// lock before reusing or replacing a session.
	if err := ctx.Err(); err != nil {
		return err
	}
	if c.forced {
		return errors.New("client is closed")
	}

	switch c.current.status() {
	case StatusActive:
		if !c.current.stalled.Load() {
			return nil
		}
	case StatusInactive:
		c.current.close()
		c.current = nil
	}

	// A draining connection has already authenticated with this same
	// server. If it started receiving packets again, reuse it instead
	// of killing its live streams to make room for a third connection.
	if c.draining.status() == StatusActive && !c.draining.stalled.Load() {
		c.current, c.draining = c.draining, c.current
		return nil
	}
	// Only close an already-dead draining session early; keep a live draining
	// session intact until the replacement authenticates so failed dials do not
	// abort recoverable TCP streams.
	if c.draining != nil && c.draining.status() == StatusInactive {
		c.draining.close()
		c.draining = nil
	}

	quicParams := c.quicParams
	if quicParams == nil {
		quicParams = &internet.QuicParams{
			BbrProfile: string(bbr.ProfileStandard),
		}
	}

	quicConfig := &quic.Config{
		InitialStreamReceiveWindow:     quicParams.InitStreamReceiveWindow,
		MaxStreamReceiveWindow:         quicParams.MaxStreamReceiveWindow,
		InitialConnectionReceiveWindow: quicParams.InitConnReceiveWindow,
		MaxConnectionReceiveWindow:     quicParams.MaxConnReceiveWindow,
		MaxIdleTimeout:                 time.Duration(quicParams.MaxIdleTimeout) * time.Second,
		KeepAlivePeriod:                time.Duration(quicParams.KeepAlivePeriod) * time.Second,
		DisablePathMTUDiscovery:        quicParams.DisablePathMtuDiscovery || (runtime.GOOS != "linux" && runtime.GOOS != "windows" && runtime.GOOS != "darwin"),
		ChromeParrot:                   !quicParams.DisableChromeParrot,
		EnableDatagrams:                true,
		MaxDatagramFrameSize:           MaxDatagramFrameSize,
		OmitMaxDatagramFrameSize:       true,
		DisablePathManager:             true,
	}
	if quicParams.InitStreamReceiveWindow == 0 {
		quicConfig.InitialStreamReceiveWindow = 8388608
	}
	if quicParams.MaxStreamReceiveWindow == 0 {
		quicConfig.MaxStreamReceiveWindow = 8388608
	}
	if quicParams.InitConnReceiveWindow == 0 {
		quicConfig.InitialConnectionReceiveWindow = 8388608 * 5 / 2
	}
	if quicParams.MaxConnReceiveWindow == 0 {
		quicConfig.MaxConnectionReceiveWindow = 8388608 * 5 / 2
	}
	if quicParams.MaxIdleTimeout == 0 {
		quicConfig.MaxIdleTimeout = 30 * time.Second
	}
	// if quicParams.KeepAlivePeriod == 0 {
	// 	quicConfig.KeepAlivePeriod = 10 * time.Second
	// }

	rawConn, err := c.finalMask.DialUDP(ctx, c.dest)
	if err != nil {
		return errors.New("failed to dial to dest").Base(err)
	}
	pktConn, udpAddr := internet.PacketConnFromConn(rawConn)

	tr := &quic.Transport{Conn: pktConn, DisableGSO: quicParams.DisableGSO}

	tlsCfg := c.buildTLSConfig()

	if !quicParams.DisableChromeParrot {
		tr.ConnectionIDGenerator = quic.ZeroLengthConnectionIDGenerator{}
		if tlsCfg != nil {
			tlsCfg.GetCertificate = nil
		}
	}

	var conn *quic.Conn
	rt := &http3.Transport{
		TLSClientConfig: tlsCfg,
		QUICConfig:      quicConfig,
		Dial: func(ctx context.Context, _ string, tlsCfg *gotls.Config, cfg *quic.Config) (*quic.Conn, error) {
			qc, err := tr.DialEarly(ctx, udpAddr, tlsCfg, cfg)
			if err != nil {
				return nil, err
			}
			conn = qc
			return qc, nil
		},
	}
	req := &http.Request{
		Method: http.MethodPost,
		URL: &url.URL{
			Scheme: "https",
			Host:   URLHost,
			Path:   URLPath,
		},
		Header: http.Header{
			RequestHeaderAuth:   []string{c.config.Auth},
			CommonHeaderCCRX:    []string{strconv.FormatUint(quicParams.BrutalDown, 10)},
			CommonHeaderPadding: []string{AuthRequestPadding.String()},
		},
	}
	closeFailedDial := func() {
		_ = rt.Close()
		if conn != nil {
			_ = conn.CloseWithError(closeErrCodeProtocolError, "")
		}
		// Transport.Close waits for ReadFrom. A dialerProxy pipe ignores
		// read deadlines, so close the packet connection first.
		_ = pktConn.Close()
		_ = tr.Close()
	}
	resp, err := rt.RoundTrip(req.WithContext(ctx))
	if err != nil {
		closeFailedDial()
		return err
	}
	_ = resp.Body.Close()

	if resp.StatusCode != StatusAuthOK {
		closeFailedDial()
		return errors.New("auth failed code ", resp.StatusCode)
	}

	// udp, _ := strconv.ParseBool(resp.Header.Get(ResponseHeaderUDPEnabled))
	remote_rx, _ := strconv.ParseUint(resp.Header.Get(CommonHeaderCCRX), 10, 64)
	tx := quicParams.BrutalUp
	errors.LogDebug(context.Background(), "ECHAccepted ", conn.ConnectionState().TLS.ECHAccepted)

	switch quicParams.Congestion {
	case "reno":
	case "bbr":
		congestion.UseBBR(conn, bbr.Profile(quicParams.BbrProfile))
	case "", "brutal":
		if tx == 0 {
			congestion.UseBBR(conn, bbr.Profile(quicParams.BbrProfile))
		} else {
			if remote_rx > 0 {
				tx = min(tx, remote_rx)
			}
			congestion.UseBrutal(conn, tx, quicParams.BrutalDisableLossCompensation)
		}
	case "force-brutal":
		congestion.UseBrutal(conn, quicParams.BrutalUp, quicParams.BrutalDisableLossCompensation)
	default:
		panic(quicParams.Congestion)
	}

	if c.current != nil {
		if c.draining != nil {
			c.draining.close()
		}
		c.draining = c.current
	}
	c.current = &clientSession{pktConn: pktConn, tr: tr, conn: conn}
	c.current.udpSM = &udpSessionManager{
		ctx:  conn.Context(),
		conn: conn,
		m:    make(map[uint32]*InterConn),
		next: 1,
	}
	go c.current.udpSM.run()
	go c.current.watchConnectionProgress()

	// Keep the authenticated session, but don't open a stream for a
	// caller canceled during the handshake.
	return ctx.Err()
}

func (c *client) unlock() {
	<-c.lock
}

func (c *client) tcp(ctx context.Context) (stat.Connection, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case c.lock <- struct{}{}:
		defer c.unlock()
	}

	err := c.dial(ctx)
	if err != nil {
		return nil, err
	}

	session := c.current
	stream, err := session.conn.OpenStream()
	if err != nil {
		return nil, err
	}

	session.streams.Add(1)
	return &interConn{
		session: session,
		stream:  stream,
		local:   session.conn.LocalAddr(),
		remote:  session.conn.RemoteAddr(),

		client: true,
		lock:   make(chan struct{}, 1),
	}, nil
}

func (c *client) udp(ctx context.Context) (stat.Connection, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case c.lock <- struct{}{}:
		defer c.unlock()
	}

	err := c.dial(ctx)
	if err != nil {
		return nil, err
	}

	return c.current.udp()
}

func (c *client) clean(force bool) {
	c.cleanCtx(context.Background(), force)
}

func (c *client) cleanCtx(ctx context.Context, force bool) {
	if force {
		c.lock <- struct{}{}
	} else {
		select {
		case <-ctx.Done():
			return
		case c.lock <- struct{}{}:
		}
	}
	if force {
		c.forced = true
	}
	// Keep the fast reset for UDP-only sessions, where an existing
	// datagram flow may never issue another dial.
	if s := c.current; s != nil && (force || s.status() == StatusInactive || (s.stalled.Load() && s.streams.Load() == 0)) {
		s.close()
		c.current = nil
	}
	if s := c.draining; s != nil && (force || s.status() == StatusInactive || s.idle()) {
		s.close()
		c.draining = nil
	}
	c.unlock()
}

type dialer struct {
	ctx      context.Context
	cancel   context.CancelFunc
	settings *internet.MemoryStreamConfig

	mu      sync.RWMutex
	closed  bool
	clients map[net.Destination]*client
}

func NewDialer(ctx context.Context, streamSettings *internet.MemoryStreamConfig) (internet.Dialer, error) {
	dialCtx, cancel := context.WithCancel(ctx)
	d := &dialer{
		ctx:      dialCtx,
		cancel:   cancel,
		settings: streamSettings,
		clients:  make(map[net.Destination]*client),
	}
	go d.cleanLoop()
	return d, nil
}

func (d *dialer) cleanLoop() {
	ticker := time.NewTicker(idleCleanupInterval)
	defer ticker.Stop()
	for {
		select {
		case <-d.ctx.Done():
			return
		case <-ticker.C:
			d.mu.RLock()
			clients := make([]*client, 0, len(d.clients))
			for _, c := range d.clients {
				clients = append(clients, c)
			}
			d.mu.RUnlock()
			for _, c := range clients {
				c.cleanCtx(d.ctx, false)
			}
		}
	}
}

func (d *dialer) Close() error {
	d.cancel()
	d.mu.Lock()
	d.closed = true
	clients := d.clients
	d.clients = nil
	d.mu.Unlock()

	for _, c := range clients {
		c.clean(true)
	}
	return nil
}

func (d *dialer) Dial(ctx context.Context, dest net.Destination) (stat.Connection, error) {
	streamSettings := d.settings
	tlsConfig := tls.ConfigFromStreamSettings(streamSettings)
	if tlsConfig == nil {
		return nil, errors.New("tls config is nil")
	}

	datagram := DatagramFromContext(ctx)
	dest.Network = net.Network_UDP

	d.mu.RLock()
	if err := d.ctx.Err(); err != nil {
		d.mu.RUnlock()
		return nil, err
	}
	if d.closed {
		d.mu.RUnlock()
		return nil, errors.New("hysteria dialer closed")
	}
	c := d.clients[dest]
	d.mu.RUnlock()

	if c == nil {
		d.mu.Lock()
		if err := d.ctx.Err(); err != nil {
			d.mu.Unlock()
			return nil, err
		}
		if d.closed {
			d.mu.Unlock()
			return nil, errors.New("hysteria dialer closed")
		}
		c = d.clients[dest]
		if c == nil {
			c = &client{
				lock:        make(chan struct{}, 1),
				dest:        dest,
				config:      streamSettings.ProtocolSettings.(*Config),
				tlsSettings: tlsConfig,
				finalMask:   streamSettings.FinalMask,
				quicParams:  streamSettings.QuicParams,
			}
			d.clients[dest] = c
		}
		d.mu.Unlock()
	}

	dialCtx, cancel := xctx.ContextWithParents(ctx, d.ctx)
	defer cancel()
	if datagram {
		return c.udp(dialCtx)
	}
	return c.tcp(dialCtx)
}
