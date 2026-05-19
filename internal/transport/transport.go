package transport

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"net"
	"time"
)

const (
	readerBuffer = 64 * 1024
)

// Conn wraps a [net.Conn] with buffered reading and implements the full [net.Conn]
// interface. It can be passed directly to [protocol.Read] and protocol.Write.
type Conn struct {
	raw net.Conn
	rd  *bufio.Reader
}

// New wraps raw in a Conn. It sets TCP_NODELAY immediately, which
// eliminates Nagle-induced latency on the hot write path.
func New(raw net.Conn) *Conn {
	if tc, ok := raw.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
	}
	return &Conn{
		raw: raw,
		rd:  bufio.NewReaderSize(raw, readerBuffer),
	}
}

func (c *Conn) PeerCertificate() *x509.Certificate {
	tlsConn, ok := c.raw.(*tls.Conn)
	if !ok {
		return nil
	}
	certs := tlsConn.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return nil
	}
	return certs[0]
}

// Read satisfies [net.Conn] and [io.Reader] via the internal [bufio.Reader].
// protocol.Read uses [io.ReadFull] on this, so every header+payload read
// becomes a single batched syscall instead of two.
func (c *Conn) Read(b []byte) (int, error) { return c.rd.Read(b) }

// Write satisfies [net.Conn] and io.Writer. MarshalWire already assembles
// the full message into one []byte, so no write-side buffering is needed.
func (c *Conn) Write(b []byte) (int, error)        { return c.raw.Write(b) }
func (c *Conn) Close() error                       { return c.raw.Close() }
func (c *Conn) LocalAddr() net.Addr                { return c.raw.LocalAddr() }
func (c *Conn) RemoteAddr() net.Addr               { return c.raw.RemoteAddr() }
func (c *Conn) SetDeadline(t time.Time) error      { return c.raw.SetDeadline(t) }
func (c *Conn) SetReadDeadline(t time.Time) error  { return c.raw.SetReadDeadline(t) }
func (c *Conn) SetWriteDeadline(t time.Time) error { return c.raw.SetWriteDeadline(t) }
