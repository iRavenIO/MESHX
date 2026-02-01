package transport

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"time"

	"github.com/quic-go/quic-go"
)

var (
	ErrConnectionClosed = errors.New("connection closed")
	ErrStreamClosed     = errors.New("stream closed")
	ErrDialTimeout      = errors.New("dial timeout")
)

// QUICTransport wraps QUIC functionality
type QUICTransport struct {
	listener *quic.Listener
	tlsConfig *tls.Config
	quicConfig *quic.Config
}

// NewQUICTransport creates a new QUIC transport
func NewQUICTransport(tlsConfig *tls.Config) *QUICTransport {
	quicConfig := &quic.Config{
		MaxIdleTimeout:  30 * time.Second,
		KeepAlivePeriod: 10 * time.Second,
		EnableDatagrams: false,
	}

	return &QUICTransport{
		tlsConfig:  tlsConfig,
		quicConfig: quicConfig,
	}
}

// Listen starts listening on the given address
func (qt *QUICTransport) Listen(ctx context.Context, addr string) error {
	udpAddr, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return err
	}

	conn, err := net.ListenUDP("udp", udpAddr)
	if err != nil {
		return err
	}

	listener, err := quic.Listen(conn, qt.tlsConfig, qt.quicConfig)
	if err != nil {
		return err
	}

	qt.listener = listener
	return nil
}

// Accept accepts a new connection
func (qt *QUICTransport) Accept(ctx context.Context) (quic.Connection, error) {
	if qt.listener == nil {
		return nil, errors.New("listener not started")
	}

	return (*qt.listener).Accept(ctx)
}

// Dial connects to a remote address
func (qt *QUICTransport) Dial(ctx context.Context, addr string) (quic.Connection, error) {
	// Strip quic:// prefix if present
	if len(addr) > 7 && addr[:7] == "quic://" {
		addr = addr[7:]
	}

	udpAddr, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return nil, err
	}

	conn, err := quic.DialAddr(ctx, udpAddr.String(), qt.tlsConfig, qt.quicConfig)
	if err != nil {
		return nil, err
	}

	return conn, nil
}

// DialWithTimeout connects to a remote address with a timeout
func (qt *QUICTransport) DialWithTimeout(addr string, timeout time.Duration) (quic.Connection, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	conn, err := qt.Dial(ctx, addr)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, ErrDialTimeout
		}
		return nil, err
	}

	return conn, nil
}

// Close closes the listener
func (qt *QUICTransport) Close() error {
	if qt.listener != nil {
		return (*qt.listener).Close()
	}
	return nil
}

// GetListener returns the underlying listener
func (qt *QUICTransport) GetListener() *quic.Listener {
	return qt.listener
}

// GenerateTLSConfig generates a TLS config for QUIC
// Note: This is a simple config for testing. In production, use proper certificates
func GenerateTLSConfig() (*tls.Config, error) {
	// Generate self-signed certificate for testing
	cert, err := generateSelfSignedCert()
	if err != nil {
		return nil, err
	}

	return &tls.Config{
		Certificates:       []tls.Certificate{cert},
		InsecureSkipVerify: true,
		NextProtos:         []string{"meshx"},
		MinVersion:         tls.VersionTLS13,
	}, nil
}

// generateSelfSignedCert generates a self-signed certificate for testing
func generateSelfSignedCert() (tls.Certificate, error) {
	cert, err := tls.X509KeyPair([]byte(testCert), []byte(testKey))
	return cert, err
}

// Test certificate (self-signed, for testing only)
const testCert = `-----BEGIN CERTIFICATE-----
MIIBhTCCASugAwIBAgIQIRi6zePL6mKjOipn+dNuaTAKBggqhkjOPQQDAjASMRAw
DgYDVQQKEwdBY21lIENvMB4XDTE3MTAyMDE5NDMwNloXDTE4MTAyMDE5NDMwNlow
EjEQMA4GA1UEChMHQWNtZSBDbzBZMBMGByqGSM49AgEGCCqGSM49AwEHA0IABD0d
7VNhbWvZLWPuj/RtHFjvtJBEwOkhbN/BnnE8rnZR8+sbwnc/KhCk3FhnpHZnQz7B
5aETbbIgmuvewdjvSBSjYzBhMA4GA1UdDwEB/wQEAwICpDATBgNVHSUEDDAKBggr
BgEFBQcDATAPBgNVHRMBAf8EBTADAQH/MCkGA1UdEQQiMCCCDmxvY2FsaG9zdDo1
NDUzgg4xMjcuMC4wLjE6NTQ1MzAKBggqhkjOPQQDAgNIADBFAiEA2zpJEPQyz6/l
Wf86aX6PepsntZv2GYlA5UpabfT2EZICICpJ5h/iI+i341gBmLiAFQOyTDT+/wQc
6MF9+Yw1Yy0t
-----END CERTIFICATE-----`

const testKey = `-----BEGIN EC PRIVATE KEY-----
MHcCAQEEIIrYSSNQFaA2Hwf1duRSxKtLYX5CB04fSeQ6tF1aY/PuoAoGCCqGSM49
AwEHoUQDQgAEPR3tU2Fta9ktY+6P9G0cWO+0kETA6SFs38GecTyudlHz6xvCdz8q
EKTcWGekdmdDPsHloRNtsiCa697B2O9IFA==
-----END EC PRIVATE KEY-----`

// QUICStream wraps a QUIC stream
type QUICStream struct {
	stream quic.Stream
}

// NewQUICStream creates a new QUIC stream wrapper
func NewQUICStream(stream quic.Stream) *QUICStream {
	return &QUICStream{stream: stream}
}

// Read reads from the stream
func (qs *QUICStream) Read(p []byte) (n int, err error) {
	return qs.stream.Read(p)
}

// Write writes to the stream
func (qs *QUICStream) Write(p []byte) (n int, err error) {
	return qs.stream.Write(p)
}

// Close closes the stream
func (qs *QUICStream) Close() error {
	return qs.stream.Close()
}

// SetDeadline sets read and write deadlines
func (qs *QUICStream) SetDeadline(t time.Time) error {
	return qs.stream.SetDeadline(t)
}

// SetReadDeadline sets the read deadline
func (qs *QUICStream) SetReadDeadline(t time.Time) error {
	return qs.stream.SetReadDeadline(t)
}

// SetWriteDeadline sets the write deadline
func (qs *QUICStream) SetWriteDeadline(t time.Time) error {
	return qs.stream.SetWriteDeadline(t)
}

// StreamID returns the stream ID
func (qs *QUICStream) StreamID() quic.StreamID {
	return qs.stream.StreamID()
}
