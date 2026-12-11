package tunnel

import (
	"context"
	"io"
	"net"
	"time"
)

type closeWriter interface {
	CloseWrite() error
}

func copyBoth(ctx context.Context, left, right net.Conn) {
	stop := context.AfterFunc(ctx, func() { closeBoth(left, right) })
	defer stop()
	defer closeBoth(left, right)
	done := make(chan struct{})
	go func() {
		copyHalf(left, right)
		close(done)
	}()
	copyHalf(right, left)
	<-done
}

func copyHalf(dst, src net.Conn) {
	_, err := io.Copy(dst, src)
	if err == nil {
		err = closeWrite(dst)
	}
	if err != nil {
		closeBoth(dst, src)
	}
}

func closeWrite(conn net.Conn) error {
	if writer, ok := conn.(closeWriter); ok {
		return writer.CloseWrite()
	}
	return conn.Close()
}

func closeBoth(left, right net.Conn) {
	closeConn(left)
	closeConn(right)
}

func closeConn(conn net.Conn) {
	conn.SetDeadline(time.Now())
	conn.Close()
}
