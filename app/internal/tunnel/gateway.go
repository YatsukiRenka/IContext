package tunnel

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/hashicorp/yamux"

	"icontext/internal/appinfo"
	"icontext/internal/config"
	"icontext/internal/pki"
	"icontext/internal/registry"
	"icontext/internal/updateproto"
)

type Gateway struct {
	group            *listenerGroup
	tlsConfig        *tls.Config
	clients          *registry.Registry
	targets          map[string]string
	handshakeTimeout time.Duration
	headerTimeout    time.Duration
	pingInterval     time.Duration
	mu               sync.Mutex
	transitionMu     sync.Mutex
	sessions         map[string]map[*gatewaySession]struct{}
	activity         map[string]*clientActivity
	clientListener   func(ClientSnapshot)
	buildListener    func(string, string, string)
	updateBundle     *updateproto.Bundle
}

type gatewaySession struct {
	ctx         context.Context
	cancel      context.CancelFunc
	conn        net.Conn
	fingerprint string
	activity    *clientActivity
	revoked     bool
	rtt         time.Duration
	rttMeasured bool
}

func NewGateway(server config.Server, clients *registry.Registry) (*Gateway, error) {
	if clients == nil {
		return nil, errors.New("tunnel: registry is required")
	}
	for target := range server.Targets {
		if target != "update" && !validTarget(target) {
			return nil, errors.New("tunnel: target names must contain 1 to 255 ASCII bytes")
		}
	}
	targets := maps.Clone(server.Targets)
	delete(targets, "update")
	tlsConfig, err := pki.ServerTLSConfig([]byte(server.PKI.CACertPEM),
		[]byte(server.PKI.ServerCertPEM), []byte(server.PKI.ServerKeyPEM), clients.IsAllowed)
	if err != nil {
		return nil, err
	}
	gateway := &Gateway{
		group: newListenerGroup(), tlsConfig: tlsConfig, clients: clients,
		targets: targets, handshakeTimeout: handshakeTimeout,
		headerTimeout: headerTimeout, pingInterval: 15 * time.Second,
		sessions: make(map[string]map[*gatewaySession]struct{}),
		activity: make(map[string]*clientActivity),
	}
	clients.SetChangeListener(gateway.registryChanged)
	return gateway, nil
}

func (gateway *Gateway) Serve(listener net.Listener) error {
	return gateway.group.serve(listener, gateway.handleConnection)
}

// The listener must not call back into the gateway.
func (gateway *Gateway) SetClientListener(listener func(ClientSnapshot)) {
	gateway.mu.Lock()
	defer gateway.mu.Unlock()
	gateway.clientListener = listener
}

func (gateway *Gateway) SetBuildListener(listener func(string, string, string)) {
	gateway.mu.Lock()
	defer gateway.mu.Unlock()
	gateway.buildListener = listener
}

func (gateway *Gateway) SetUpdateBundle(bundle *updateproto.Bundle) {
	gateway.mu.Lock()
	defer gateway.mu.Unlock()
	gateway.updateBundle = bundle
}

func (gateway *Gateway) Close() error {
	return gateway.group.close()
}

func (gateway *Gateway) handleConnection(ctx context.Context, raw net.Conn) {
	conn := tls.Server(raw, gateway.tlsConfig)
	if err := gateway.handshake(ctx, conn); err != nil {
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	session := &gatewaySession{
		ctx: ctx, cancel: cancel, conn: raw,
		fingerprint: pki.Fingerprint(conn.ConnectionState().PeerCertificates[0]),
	}
	if !gateway.attach(session) {
		return
	}
	defer gateway.detach(session)
	mux, err := yamux.Server(conn, muxConfig())
	if err != nil {
		return
	}
	gateway.serveSession(session, mux)
}

func (gateway *Gateway) handshake(ctx context.Context, conn *tls.Conn) error {
	ctx, cancel := context.WithTimeout(ctx, gateway.handshakeTimeout)
	defer cancel()
	if err := conn.SetDeadline(time.Now().Add(gateway.handshakeTimeout)); err != nil {
		return err
	}
	if err := conn.HandshakeContext(ctx); err != nil {
		return err
	}
	return conn.SetDeadline(time.Time{})
}

func (gateway *Gateway) serveSession(session *gatewaySession, mux *yamux.Session) {
	var wait sync.WaitGroup
	defer func() {
		session.cancel()
		// Close TCP first so TLS close_notify cannot delay revocation or shutdown.
		session.conn.Close()
		mux.Close()
		wait.Wait()
	}()
	wait.Add(1)
	go func() {
		defer wait.Done()
		gateway.measureRTT(session, mux)
	}()
	for {
		stream, err := mux.AcceptStream()
		if err != nil {
			return
		}
		if !gateway.beginStream(session) {
			stream.Close()
			return
		}
		wait.Add(1)
		go func() {
			defer wait.Done()
			defer gateway.endStream(session)
			gateway.handleStream(session, stream)
		}()
	}
}

func (gateway *Gateway) handleStream(session *gatewaySession, stream *yamux.Stream) {
	defer closeConn(stream)
	target, err := readTarget(stream, gateway.headerTimeout)
	if err != nil {
		return
	}
	address, known := gateway.targets[target]
	if target == "update" {
		gateway.mu.Lock()
		bundle := gateway.updateBundle
		gateway.mu.Unlock()
		if bundle == nil {
			gateway.writeStatus(stream, StatusUnknownTarget)
			return
		}
		if err := gateway.writeStatus(stream, StatusOK); err != nil {
			return
		}
		gateway.handleUpdateStream(session, stream, bundle)
		return
	}
	if !known || !validTarget(target) {
		gateway.writeStatus(stream, StatusUnknownTarget)
		return
	}
	dialer := net.Dialer{Timeout: targetDialTimeout}
	backend, err := dialer.DialContext(session.ctx, "tcp", address)
	if err != nil {
		gateway.writeStatus(stream, StatusDialFailed)
		return
	}
	defer backend.Close()
	if err := gateway.writeStatus(stream, StatusOK); err != nil {
		return
	}
	metered := &meteredStream{Stream: stream, activity: session.activity}
	copyBoth(session.ctx, metered, backend)
}

func (gateway *Gateway) handleUpdateStream(session *gatewaySession, stream *yamux.Stream, bundle *updateproto.Bundle) {
	stream.SetDeadline(time.Now().Add(gateway.headerTimeout))
	request, err := http.ReadRequest(bufio.NewReader(stream))
	if err != nil || stream.SetDeadline(time.Time{}) != nil {
		return
	}
	defer request.Body.Close()
	if request.Method != http.MethodGet {
		writeUpdateResponse(stream, http.StatusMethodNotAllowed, "", 0, nil)
		return
	}
	manifest, err := bundle.Manifest()
	if request.URL.Path == "/manifest" {
		current := request.Header.Get("X-IContext-Build-ID")
		offered := ""
		if err == nil && appinfo.Newer(manifest.BuildID, current) {
			offered = manifest.BuildID
		}
		gateway.reportBuild(session.fingerprint, current, offered)
	}
	if err != nil {
		writeUpdateResponse(stream, http.StatusNotFound, "", 0, nil)
		return
	}
	switch request.URL.Path {
	case "/manifest":
		current := request.Header.Get("X-IContext-Build-ID")
		offered := ""
		if appinfo.Newer(manifest.BuildID, current) {
			offered = manifest.BuildID
		}
		body, err := json.Marshal(manifest)
		if err != nil {
			writeUpdateResponse(stream, http.StatusInternalServerError, "", 0, nil)
			return
		}
		response := &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(body)), ContentLength: int64(len(body))}
		response.Header.Set("Content-Type", "application/json")
		response.Header.Set("X-IContext-Offer", offered)
		response.Write(stream)
	case "/client.exe":
		if request.URL.Query().Get("build") != manifest.BuildID || !appinfo.Newer(manifest.BuildID, request.URL.Query().Get("current")) {
			writeUpdateResponse(stream, http.StatusNotFound, "", 0, nil)
			return
		}
		file, latest, err := bundle.Open()
		if err != nil || latest != manifest {
			if file != nil {
				file.Close()
			}
			writeUpdateResponse(stream, http.StatusConflict, "", 0, nil)
			return
		}
		defer file.Close()
		response := &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: file, ContentLength: manifest.Size}
		response.Header.Set("Content-Type", "application/vnd.microsoft.portable-executable")
		response.Header.Set("X-IContext-Build-ID", manifest.BuildID)
		response.Header.Set("X-IContext-SHA256", manifest.SHA256)
		response.Write(stream)
	default:
		writeUpdateResponse(stream, http.StatusNotFound, "", 0, nil)
	}
}

func writeUpdateResponse(stream io.Writer, status int, contentType string, size int64, body io.Reader) {
	response := &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(body), ContentLength: size}
	if body == nil {
		response.Body = http.NoBody
		response.ContentLength = 0
	}
	if contentType != "" {
		response.Header.Set("Content-Type", contentType)
	}
	response.Write(stream)
}

func (gateway *Gateway) reportBuild(fingerprint, current, offered string) {
	client, found := gateway.clients.Lookup(fingerprint)
	if !found {
		return
	}
	if !appinfo.IsValidBuildID(current) {
		current = ""
	}
	_ = gateway.clients.ReportBuild(fingerprint, current)
	gateway.mu.Lock()
	listener := gateway.buildListener
	gateway.mu.Unlock()
	if listener != nil {
		listener(client.Name, current, offered)
	}
}

func (gateway *Gateway) writeStatus(stream *yamux.Stream, status byte) error {
	stream.SetWriteDeadline(time.Now().Add(gateway.headerTimeout))
	defer stream.SetWriteDeadline(time.Time{})
	_, err := stream.Write([]byte{status})
	return err
}

func (gateway *Gateway) registryChanged(fingerprint string) {
	gateway.mu.Lock()
	sessions := make([]*gatewaySession, 0, len(gateway.sessions[fingerprint]))
	for session := range gateway.sessions[fingerprint] {
		sessions = append(sessions, session)
	}
	gateway.mu.Unlock()
	if len(sessions) == 0 || gateway.clients.IsAllowed(fingerprint) {
		return
	}
	gateway.mu.Lock()
	for _, session := range sessions {
		session.revoked = true
	}
	gateway.mu.Unlock()
	for _, session := range sessions {
		session.cancel()
		session.conn.Close()
	}
}
