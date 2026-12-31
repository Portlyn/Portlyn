package proxy

import (
	"bufio"
	"errors"
	"io"
	"net"
	"net/http"
	"sync/atomic"
)

// requestMeter counts what a visitor sends, and what goes both ways once a
// connection was upgraded. The response writer does not see that any more.
type requestMeter struct {
	in, out atomic.Int64
}

func (m *requestMeter) wrap(w http.ResponseWriter, r *http.Request) http.ResponseWriter {
	if r.Body != nil && r.Body != http.NoBody {
		r.Body = &meteredBody{ReadCloser: r.Body, read: &m.in}
	}
	if inner, ok := w.(http1Writer); ok {
		return &meteredWriter{http1Writer: inner, meter: m}
	}
	return w
}

type meteredBody struct {
	io.ReadCloser
	read *atomic.Int64
}

func (b *meteredBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.read.Add(int64(n))
	return n, err
}

// http1Writer is what the server hands out for HTTP/1. Only that can be
// upgraded.
type http1Writer interface {
	http.ResponseWriter
	http.Flusher
	http.Hijacker
	io.ReaderFrom
}

type meteredWriter struct {
	http1Writer
	meter *requestMeter
}

func (w *meteredWriter) Unwrap() http.ResponseWriter { return w.http1Writer }

func (w *meteredWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, buffered, err := w.http1Writer.Hijack()
	if err != nil {
		return nil, nil, err
	}
	return &meteredConn{Conn: conn, meter: w.meter}, buffered, nil
}

type meteredConn struct {
	net.Conn
	meter *requestMeter
}

func (c *meteredConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.meter.in.Add(int64(n))
	return n, err
}

func (c *meteredConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	c.meter.out.Add(int64(n))
	return n, err
}

func (c *meteredConn) CloseWrite() error {
	if conn, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return conn.CloseWrite()
	}
	return errors.ErrUnsupported
}
