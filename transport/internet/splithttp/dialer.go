package splithttp

import (
	"context"
	gotls "crypto/tls"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/apernet/quic-go"
	"github.com/apernet/quic-go/http3"
	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/buf"
	xctx "github.com/xtls/xray-core/common/ctx"
	"github.com/xtls/xray-core/common/errors"
	"github.com/xtls/xray-core/common/http2"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/pipe"
	"github.com/xtls/xray-core/common/signal/done"
	"github.com/xtls/xray-core/transport/internet"
	"github.com/xtls/xray-core/transport/internet/browser_dialer"
	"github.com/xtls/xray-core/transport/internet/hysteria/congestion"
	"github.com/xtls/xray-core/transport/internet/hysteria/congestion/bbr"
	"github.com/xtls/xray-core/transport/internet/reality"
	"github.com/xtls/xray-core/transport/internet/stat"
	"github.com/xtls/xray-core/transport/internet/tls"
)

type dialerConf struct {
	net.Destination
	*internet.MemoryStreamConfig
}

type dialer struct {
	h2       h2Connections
	ctx      context.Context
	cancel   context.CancelFunc
	settings *internet.MemoryStreamConfig

	mu     sync.Mutex
	closed bool
	xmux   map[dialerConf]*XmuxManager
}

func NewDialer(ctx context.Context, streamSettings *internet.MemoryStreamConfig) (internet.Dialer, error) {
	ctx, cancel := context.WithCancel(ctx)
	return &dialer{
		ctx:      ctx,
		cancel:   cancel,
		settings: streamSettings,
		xmux:     make(map[dialerConf]*XmuxManager),
	}, nil
}

func (d *dialer) Close() error {
	d.cancel()
	d.mu.Lock()
	d.closed = true
	managers := d.xmux
	d.xmux = nil
	var clients []*XmuxClient
	for _, m := range managers {
		clients = append(clients, m.detachClients()...)
	}
	d.mu.Unlock()

	d.h2.closeAll()
	closeXmuxClients(clients)
	return nil
}

func (d *dialer) getHTTPClient(ctx context.Context, dest net.Destination, streamSettings *internet.MemoryStreamConfig) (DialerClient, *XmuxClient, error) {
	return d.getHTTPClientOpt(ctx, dest, streamSettings, false, false)
}

func (d *dialer) getHTTPClientOpt(ctx context.Context, dest net.Destination, streamSettings *internet.MemoryStreamConfig, retainRunning, retainInflight bool) (DialerClient, *XmuxClient, error) {
	realityConfig := reality.ConfigFromStreamSettings(streamSettings)

	if browser_dialer.HasBrowserDialer() && realityConfig == nil {
		return &BrowserDialerClient{transportConfig: streamSettings.ProtocolSettings.(*Config)}, nil, nil
	}

	d.mu.Lock()
	if err := d.ctx.Err(); err != nil {
		d.mu.Unlock()
		return nil, nil, err
	}
	if d.closed {
		d.mu.Unlock()
		return nil, nil, errors.New("XHTTP dialer closed")
	}

	key := dialerConf{dest, streamSettings}
	xmuxManager, found := d.xmux[key]
	if !found {
		transportConfig := streamSettings.ProtocolSettings.(*Config)

		var h2Config *http.HTTP2Config
		version := decideHTTPVersion(tls.ConfigFromStreamSettings(streamSettings), realityConfig)
		if version == "2" || version == "auto" {
			var err error
			h2Config, err = transportConfig.parseH2Params()
			if err != nil {
				d.mu.Unlock()
				return nil, nil, err
			}
		}

		xmuxManager = NewXmuxManager(transportConfig.Xmux, func() XmuxConn {
			return d.createHTTPClient(dest, streamSettings, h2Config)
		})
		d.xmux[key] = xmuxManager
	}

	xmuxClient, retired := xmuxManager.getXmuxClientRetiring(ctx, true)
	if xmuxClient != nil {
		if retainRunning {
			xmuxClient.AddRunning()
		}
		if retainInflight {
			xmuxClient.addInflight()
		}
	}
	d.mu.Unlock()

	closeRetiredXmuxClients(retired)
	return xmuxClient.XmuxConn.(DialerClient), xmuxClient, nil
}

func decideHTTPVersion(tlsConfig *tls.Config, realityConfig *reality.Config) string {
	if realityConfig != nil {
		return "2"
	}
	if tlsConfig == nil {
		return "1.1"
	}
	if len(tlsConfig.NextProtocol) == 1 {
		switch tlsConfig.NextProtocol[0] {
		case "h3":
			return "3"
		case "http/1.1":
			if tls.GetFingerprint(tlsConfig.Fingerprint) == nil { // uTLS may offer h2 even when only HTTP/1.1 is configured.
				return "1.1"
			}
		}
	}

	return "auto"
}

func (d *dialer) createHTTPClient(dest net.Destination, streamSettings *internet.MemoryStreamConfig, h2Config *http.HTTP2Config) DialerClient {
	tlsConfig := tls.ConfigFromStreamSettings(streamSettings)
	realityConfig := reality.ConfigFromStreamSettings(streamSettings)

	httpVersion := decideHTTPVersion(tlsConfig, realityConfig)
	if httpVersion == "3" {
		dest.Network = net.Network_UDP // better to keep this line
	}

	var gotlsConfig *gotls.Config
	browser, userAgent := http2.Chromium, "chrome"

	if tlsConfig != nil {
		gotlsConfig = tlsConfig.GetTLSConfig(tls.WithDestination(dest))
		browser, userAgent = tls.GetBrowser(tlsConfig.Fingerprint)
	}
	if realityConfig != nil {
		browser, userAgent = tls.GetBrowser(realityConfig.Fingerprint)
	}

	transportConfig := streamSettings.ProtocolSettings.(*Config)
	if browser != http2.Chromium && httpVersion != "3" {
		transportConfig = transportConfig.withUserAgent(userAgent)
	}

	dialContext := func(ctxInner context.Context) (net.Conn, error) {
		conn, err := streamSettings.FinalMask.DialTCP(ctxInner, dest)
		if err != nil {
			return nil, err
		}

		if realityConfig != nil {
			return reality.UClient(conn, realityConfig, ctxInner, dest)
		}

		if gotlsConfig != nil {
			if fingerprint := tls.GetFingerprint(tlsConfig.Fingerprint); fingerprint != nil {
				conn = tls.UClient(conn, gotlsConfig, fingerprint)
			} else {
				conn = tls.Client(conn, gotlsConfig)
			}
			handshakeCtx, cancel := context.WithTimeout(ctxInner, 10*time.Second)
			defer cancel()
			if err := conn.(tls.Interface).HandshakeContext(handshakeCtx); err != nil {
				_ = conn.Close()
				return nil, err
			}
		}

		return conn, nil
	}

	var keepAlivePeriod time.Duration
	if streamSettings.ProtocolSettings.(*Config).Xmux != nil {
		keepAlivePeriod = time.Duration(streamSettings.ProtocolSettings.(*Config).Xmux.HKeepAlivePeriod) * time.Second
	}

	clientCtx, cancel := context.WithCancel(d.ctx)
	client := &DefaultDialerClient{
		ctx:             clientCtx,
		cancel:          cancel,
		transportConfig: transportConfig,
	}

	trackedDial := func(ctxInner context.Context) (net.Conn, error) {
		conn, err := dialContext(ctxInner)
		if err != nil {
			return nil, err
		}
		return d.h2.track(conn)
	}

	httpConfig := http2.ClientConfig{
		Dial:            trackedDial,
		HTTP2:           h2Config,
		IdleConnTimeout: net.ConnIdleTimeout,
		ReadIdleTimeout: max(keepAlivePeriod, 0),
		// Keep-alives break chunked downloads with our custom dialer.
		DisableHTTP1KeepAlives: true,
		Browser:                browser,
	}

	if keepAlivePeriod == 0 {
		httpConfig.ReadIdleTimeout = tls.BrowserKeepAlivePeriod(browser)
	}

	var transport http.RoundTripper

	switch httpVersion {
	case "3":
		quicParams := streamSettings.QuicParams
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
			MaxIncomingStreams:             quicParams.MaxIncomingStreams,
			DisablePathMTUDiscovery:        quicParams.DisablePathMtuDiscovery || (runtime.GOOS != "linux" && runtime.GOOS != "windows" && runtime.GOOS != "darwin"),
			ChromeParrot:                   !quicParams.DisableChromeParrot,
		}
		if quicParams.MaxIdleTimeout == 0 {
			quicConfig.MaxIdleTimeout = net.ConnIdleTimeout
		}
		if quicParams.KeepAlivePeriod == 0 {
			if keepAlivePeriod == 0 {
				quicConfig.KeepAlivePeriod = net.QuicgoH3KeepAlivePeriod
			} else if keepAlivePeriod > 0 {
				quicConfig.KeepAlivePeriod = keepAlivePeriod
			}
		}
		if quicParams.MaxIncomingStreams == 0 {
			// these two are defaults of quic-go/http3. the default of quic-go (no
			// http3) is different, so it is hardcoded here for clarity.
			// https://github.com/quic-go/quic-go/blob/b8ea5c798155950fb5bbfdd06cad1939c9355878/http3/client.go#L36-L39
			quicConfig.MaxIncomingStreams = -1
		}

		transport = &http3.Transport{
			QUICConfig:      quicConfig,
			TLSClientConfig: gotlsConfig,
			Dial: func(ctx context.Context, addr string, tlsCfg *gotls.Config, cfg *quic.Config) (*quic.Conn, error) {
				dialCtx, cancelDial := xctx.ContextWithParents(ctx, clientCtx)
				defer cancelDial()
				rawConn, err := streamSettings.FinalMask.DialUDP(dialCtx, dest)
				if err != nil {
					return nil, errors.New("failed to dial to dest").Base(err)
				}
				pktConn, udpAddr := internet.PacketConnFromConn(rawConn)

				tr := &quic.Transport{Conn: pktConn, DisableGSO: quicParams.DisableGSO}

				if !quicParams.DisableChromeParrot {
					tr.ConnectionIDGenerator = quic.ZeroLengthConnectionIDGenerator{}
					tlsCfg.GetCertificate = nil
				}

				conn, err := tr.DialEarly(dialCtx, udpAddr, tlsCfg, cfg)
				if err != nil {
					// pktConn first: tr.Close() waits for the read from it to return, which with dialerProxy has no deadline
					pktConn.Close()
					tr.Close()
					return nil, err
				}
				stopConn := context.AfterFunc(clientCtx, func() {
					_ = conn.CloseWithError(quic.ApplicationErrorCode(http3.ErrCodeNoError), "")
				})
				context.AfterFunc(conn.Context(), func() {
					stopConn()
					pktConn.Close()
					tr.Close()
				})

				switch quicParams.Congestion {
				case "reno":
				case "", "bbr":
					congestion.UseBBR(conn, bbr.Profile(quicParams.BbrProfile))
				case "force-brutal":
					congestion.UseBrutal(conn, quicParams.BrutalUp, quicParams.BrutalDisableLossCompensation)
				default:
					panic(quicParams.Congestion)
				}

				return conn, nil
			},
		}
	case "2":
		transport = httpConfig.NewHTTP2Transport()
	case "auto":
		transport = &http2.ALPNTransport{
			ClientConfig:     httpConfig,
			BaseContext:      clientCtx,
			OnProtocolChange: func() { client.closed.Store(true) },
		}
	default:
		streamTransport := httpConfig.NewHTTP1Transport()
		transport = streamTransport
		packetTransport := streamTransport.Clone()
		packetTransport.DisableKeepAlives = false
		// Bound concurrent uploads when a peer accepts data but delays replies.
		packetTransport.MaxConnsPerHost = 6
		client.packetTransport = packetTransport
	}

	client.client = &http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return client
}

func (d *dialer) Dial(ctx context.Context, dest net.Destination) (result stat.Connection, dialErr error) {
	streamSettings := d.settings
	tlsConfig := tls.ConfigFromStreamSettings(streamSettings)
	realityConfig := reality.ConfigFromStreamSettings(streamSettings)

	httpVersion := decideHTTPVersion(tlsConfig, realityConfig)
	if httpVersion == "3" {
		dest.Network = net.Network_UDP
	}

	transportConfiguration := streamSettings.ProtocolSettings.(*Config)
	var requestURL url.URL

	if tlsConfig != nil || realityConfig != nil {
		requestURL.Scheme = "https"
	} else {
		requestURL.Scheme = "http"
	}
	requestURL.Host = transportConfiguration.Host
	if requestURL.Host == "" && tlsConfig != nil {
		requestURL.Host = tlsConfig.ServerName
	}
	if requestURL.Host == "" && realityConfig != nil {
		requestURL.Host = realityConfig.ServerName
	}
	if requestURL.Host == "" {
		requestURL.Host = dest.Address.String()
	}
	if browser_dialer.HasBrowserDialer() && realityConfig == nil {
		// For Browser Dialer's optimized IP and non-standard port
		if !(requestURL.Scheme == "http" && dest.Port == 80) && !(requestURL.Scheme == "https" && dest.Port == 443) {
			requestURL.Host += ":" + dest.Port.String()
		}
	}

	requestURL.Path = transportConfiguration.GetNormalizedPath()
	requestURL.RawQuery = transportConfiguration.GetNormalizedQuery()

	httpClient, xmuxClient, err := d.getHTTPClientOpt(ctx, dest, streamSettings, true, false)
	if err != nil {
		return nil, err
	}
	var ownedXmux []*XmuxClient
	if xmuxClient != nil {
		ownedXmux = append(ownedXmux, xmuxClient)
	}
	defer func() {
		for _, c := range ownedXmux {
			c.DoneRunning()
		}
	}()

	mode := transportConfiguration.Mode
	if mode == "" || mode == "auto" {
		mode = "packet-up"
		if realityConfig != nil {
			mode = "stream-one"
			if transportConfiguration.DownloadSettings != nil {
				mode = "stream-up"
			}
		}
	}

	sessionId := ""
	if mode != "stream-one" {
		sessionId = transportConfiguration.GenerateSessionID()
	}

	errors.LogInfo(ctx, fmt.Sprintf("XHTTP is dialing to %s, mode %s, HTTP version %s, host %s", dest, mode, httpVersion, requestURL.Host))

	requestURL2 := requestURL
	httpClient2 := httpClient
	xmuxClient2 := xmuxClient
	if transportConfiguration.DownloadSettings != nil {
		d.mu.Lock()
		if streamSettings.DownloadSettings == nil {
			streamSettings.DownloadSettings = common.Must2(internet.ToMemoryStreamConfig(transportConfiguration.DownloadSettings))
			streamSettings.DownloadSettings.FinalMask.OwnerCtx = d.ctx
			if streamSettings.SocketSettings != nil && streamSettings.SocketSettings.Penetrate {
				streamSettings.DownloadSettings.SocketSettings = streamSettings.SocketSettings
			}
		}
		d.mu.Unlock()
		memory2 := streamSettings.DownloadSettings
		dest2 := *memory2.Destination // just panic
		tlsConfig2 := tls.ConfigFromStreamSettings(memory2)
		realityConfig2 := reality.ConfigFromStreamSettings(memory2)
		httpVersion2 := decideHTTPVersion(tlsConfig2, realityConfig2)
		if httpVersion2 == "3" {
			dest2.Network = net.Network_UDP
		}
		if tlsConfig2 != nil || realityConfig2 != nil {
			requestURL2.Scheme = "https"
		} else {
			requestURL2.Scheme = "http"
		}
		config2 := memory2.ProtocolSettings.(*Config)
		requestURL2.Host = config2.Host
		if requestURL2.Host == "" && tlsConfig2 != nil {
			requestURL2.Host = tlsConfig2.ServerName
		}
		if requestURL2.Host == "" && realityConfig2 != nil {
			requestURL2.Host = realityConfig2.ServerName
		}
		if requestURL2.Host == "" {
			requestURL2.Host = dest2.Address.String()
		}
		if browser_dialer.HasBrowserDialer() && realityConfig2 == nil {
			// For Browser Dialer's optimized IP and non-standard port
			if !(requestURL2.Scheme == "http" && dest2.Port == 80) && !(requestURL2.Scheme == "https" && dest2.Port == 443) {
				requestURL2.Host += ":" + dest2.Port.String()
			}
		}
		requestURL2.Path = config2.GetNormalizedPath()
		requestURL2.RawQuery = config2.GetNormalizedQuery()
		httpClient2, xmuxClient2, err = d.getHTTPClientOpt(ctx, dest2, memory2, true, false)
		if err != nil {
			return nil, err
		}
		if xmuxClient2 != nil {
			ownedXmux = append(ownedXmux, xmuxClient2)
		}
		errors.LogInfo(ctx, fmt.Sprintf("XHTTP is downloading from %s, mode %s, HTTP version %s, host %s", dest2, "stream-down", httpVersion2, requestURL2.Host))
	}

	var closed atomic.Int32
	connOwned := ownedXmux
	ownedXmux = nil

	// The caller owns setup; a successfully returned connection owns the requests.
	streamCtx, cancelStreams := xctx.ContextWithParents(context.WithoutCancel(ctx), d.ctx)
	stopDialCancel := context.AfterFunc(ctx, cancelStreams)
	reader, writer := io.Pipe()
	conn := splitConn{
		writer: writer,
		onClose: func() {
			if closed.Add(1) > 1 {
				return
			}
			cancelStreams()
			for _, c := range connOwned {
				c.DoneRunning()
			}
		},
	}

	committed := false
	defer func() {
		stopDialCancel()
		if !committed {
			conn.Close()
			return
		}
		if err := ctx.Err(); err != nil {
			result, dialErr = nil, err
		}
		if dialErr != nil {
			conn.Close()
		}
	}()

	if mode == "stream-one" {
		requestURL.Path = transportConfiguration.GetNormalizedPath()
		if xmuxClient != nil {
			xmuxClient.LeftRequests.Add(-1)
		}
		conn.reader, conn.remoteAddr, conn.localAddr, err = httpClient.OpenStream(streamCtx, requestURL.String(), sessionId, reader, false)
		if err != nil {
			return nil, err
		}
		committed = true
		return stat.Connection(&conn), nil
	} else { // stream-down
		if xmuxClient2 != nil {
			xmuxClient2.LeftRequests.Add(-1)
		}
		conn.reader, conn.remoteAddr, conn.localAddr, err = httpClient2.OpenStream(streamCtx, requestURL2.String(), sessionId, nil, false)
		if err != nil {
			return nil, err
		}
	}
	if mode == "stream-up" {
		if xmuxClient != nil {
			xmuxClient.LeftRequests.Add(-1)
		}
		_, _, _, err = httpClient.OpenStream(streamCtx, requestURL.String(), sessionId, reader, true)
		if err != nil {
			return nil, err
		}
		committed = true
		return stat.Connection(&conn), nil
	}

	scMaxEachPostBytes := transportConfiguration.GetNormalizedScMaxEachPostBytes()
	scMinPostsIntervalMs := transportConfiguration.GetNormalizedScMinPostsIntervalMs()

	if scMaxEachPostBytes.From <= 0 {
		panic("`scMaxEachPostBytes` should be bigger than 0")
	}

	maxUploadSize := scMaxEachPostBytes.rand()
	uploadPipeReader, uploadPipeWriter := newUploadPipe(streamCtx, maxUploadSize)

	conn.writer = uploadWriter{
		uploadPipeWriter,
		maxUploadSize,
	}

	go func() {
		var seq int64
		var lastWrite time.Time

		dynamicHTTPClient := httpClient
		dynamicXmuxClient := xmuxClient
		var heldXmuxClient *XmuxClient
		defer func() {
			if heldXmuxClient != nil {
				heldXmuxClient.doneInflight()
			}
		}()
		for {
			// by offloading the uploads into a buffered pipe, multiple conn.Write
			// calls get automatically batched together into larger POST requests.
			// without batching, bandwidth is extremely limited.
			remainder, err := uploadPipeReader.ReadMultiBuffer()
			if err != nil {
				break
			}

			doSplit := atomic.Bool{}
			for doSplit.Store(true); doSplit.Load(); {
				var chunk buf.MultiBuffer
				remainder, chunk = buf.SplitSize(remainder, maxUploadSize)
				if chunk.IsEmpty() {
					break
				}

				wroteRequest := done.New()

				ctx := httptrace.WithClientTrace(streamCtx, &httptrace.ClientTrace{
					WroteRequest: func(httptrace.WroteRequestInfo) {
						wroteRequest.Close()
					},
				})

				seqStr := strconv.FormatInt(seq, 10)
				seq += 1

				var delay time.Duration
				if scMinPostsIntervalMs.From > 0 {
					delay = time.Duration(scMinPostsIntervalMs.rand())*time.Millisecond - time.Since(lastWrite)
				}
				if !waitForPost(streamCtx, delay) {
					buf.ReleaseMulti(chunk)
					buf.ReleaseMulti(remainder)
					uploadPipeReader.Interrupt()
					return
				}

				lastWrite = time.Now()

				if dynamicXmuxClient != nil && (dynamicXmuxClient.LeftRequests.Add(-1) <= 0 ||
					(dynamicXmuxClient.UnreusableAt != time.Time{} && lastWrite.After(dynamicXmuxClient.UnreusableAt))) {
					newHTTP, newXmux, err := d.getHTTPClientOpt(ctx, dest, streamSettings, false, true)
					if err != nil {
						buf.ReleaseMulti(chunk)
						buf.ReleaseMulti(remainder)
						errors.LogInfoInner(ctx, err, "failed to get upload client")
						uploadPipeReader.Interrupt()
						return
					}
					if heldXmuxClient != nil {
						heldXmuxClient.doneInflight()
					}
					heldXmuxClient = newXmux
					dynamicHTTPClient = newHTTP
					dynamicXmuxClient = newXmux
				}

				reqXmux := dynamicXmuxClient
				if reqXmux != nil {
					reqXmux.addInflight()
				}
				go func(hClient DialerClient, xClient *XmuxClient) {
					if xClient != nil {
						defer xClient.doneInflight()
					}
					err := hClient.PostPacket(
						ctx,
						requestURL.String(),
						sessionId,
						seqStr,
						chunk,
					)
					wroteRequest.Close()
					if err != nil {
						errors.LogInfoInner(ctx, err, "failed to send upload")
						uploadPipeReader.Interrupt()
						doSplit.Store(false)
					}
				}(dynamicHTTPClient, reqXmux)

				if _, ok := dynamicHTTPClient.(*DefaultDialerClient); ok {
					<-wroteRequest.Wait()
				}
			}
			buf.ReleaseMulti(remainder)
		}
	}()

	committed = true
	return stat.Connection(&conn), nil
}

func newUploadPipe(ctx context.Context, maxUploadSize int32) (*pipe.Reader, *pipe.Writer) {
	// The pipe permits one more buffer when its length equals the limit.
	reader, writer := pipe.New(pipe.WithSizeLimit(max(0, maxUploadSize-buf.Size)))
	// An idle uploader may be blocked in ReadMultiBuffer when its dialer closes.
	context.AfterFunc(ctx, reader.Interrupt)
	return reader, writer
}

// waitForPost preserves packet pacing while allowing Close to stop a pending upload.
func waitForPost(ctx context.Context, delay time.Duration) bool {
	if delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return false
		case <-timer.C:
		}
	}
	return ctx.Err() == nil
}

// A wrapper around pipe that ensures the size limit is exactly honored.
//
// The MultiBuffer pipe accepts any single WriteMultiBuffer call even if that
// single MultiBuffer exceeds the size limit, and then starts blocking on the
// next WriteMultiBuffer call. This means that ReadMultiBuffer can return more
// bytes than the size limit. We work around this by splitting a potentially
// too large write up into multiple.
type uploadWriter struct {
	*pipe.Writer
	maxLen int32
}

func (w uploadWriter) Write(b []byte) (int, error) {
	/*
		capacity := int(w.maxLen - w.Len())
		if capacity > 0 && capacity < len(b) {
			b = b[:capacity]
		}
	*/

	buffer := buf.MultiBufferContainer{}
	common.Must2(buffer.Write(b))

	var writed int
	for i, buff := range buffer.MultiBuffer {
		n := int(buff.Len())
		err := w.WriteMultiBuffer(buf.MultiBuffer{buff})
		if err != nil {
			buf.ReleaseMulti(buffer.MultiBuffer[i+1:])
			return writed, err
		}
		writed += n
	}
	return writed, nil
}
