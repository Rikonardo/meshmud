package dtcp

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Rikonardo/meshmud/internal/common"
)

type DownlinkTCPListener struct {
	logger  *slog.Logger
	config  *DownlinkTCPConfig
	uplink  *common.Uplink
	running atomic.Bool

	lastSentFrame *common.Frame
}

func NewDownlinkTCP(logger *slog.Logger, config *DownlinkTCPConfig, uplink *common.Uplink) *DownlinkTCPListener {
	return &DownlinkTCPListener{
		logger: logger,
		config: config,
		uplink: uplink,
	}
}

func (l *DownlinkTCPListener) Run(ctx context.Context) error {
	if !l.running.CompareAndSwap(false, true) {
		return common.ErrDownlinkIsAlreadyRunning
	}

	ln, err := net.ListenTCP("tcp", l.config.addressParsed)
	if err != nil {
		l.running.Store(false)
		return err
	}

	if l.config.Advertise {
		go advertiseDownlink(
			ctx,
			l.uplink,
			l.logger,
			l.config.AdvertiseShortname,
			l.config.AdvertiseHostname,
			uint16(l.config.addressParsed.Port),
		)
	}

	activeConns := sync.Map{} // map[net.Conn]struct{}
	connsCount := atomic.Int32{}

	go func() {
		<-ctx.Done()
		_ = ln.Close()

		activeConns.Range(func(key, _ any) bool {
			_ = key.(net.Conn).Close()
			return true
		})
	}()

	go func() {
		defer func() {
			l.running.Store(false)
		}()

		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}

			if l.config.MeshPacketDedupe && connsCount.Load() > 0 {
				l.logger.Warn("rejecting downlink connection: already have an active connection and mesh_packet_dedupe is enabled")
				_ = conn.Close()
				continue
			}

			activeConns.Store(conn, struct{}{})
			connsCount.Add(1)

			go func(c net.Conn) {
				defer func() {
					activeConns.Delete(c)
					connsCount.Add(-1)
					_ = c.Close()
				}()

				l.handleConn(c)
			}(conn)
		}
	}()

	return nil
}

func (l *DownlinkTCPListener) handleConn(c net.Conn) {
	toUplink := make(chan *common.Frame)

	defer close(toUplink)

	fromUplink, ok := l.uplink.AttachClient(
		l.logger.With("remote-addr", c.RemoteAddr().String()),
		toUplink,
		l.config.MeshPacketBuffer,
		l.lastSentFrame,
	)
	if !ok {
		l.logger.Warn("rejecting downlink connection: uplink is not accepting clients")
		return
	}

	go func() {
		defer func() {
			_ = c.Close() // signal the other goroutine to stop
		}()

		for frame := range fromUplink {
			_ = c.SetWriteDeadline(time.Now().Add(*l.config.WriteTimeout))

			_, err := frame.WriteTo(c)
			if err != nil {
				if !errors.Is(err, net.ErrClosed) {
					l.logger.Warn("error writing to downlink connection", "error", err)
				}
				return
			}

			_ = c.SetWriteDeadline(time.Time{})

			if l.config.MeshPacketDedupe {
				l.lastSentFrame = frame
			}
		}
	}()

	collector := common.NewFrameCollector(l.logger)

	var readBuf [1024]byte

	for {
		read, err := c.Read(readBuf[:])
		if err != nil {
			if !errors.Is(err, net.ErrClosed) {
				l.logger.Warn("error reading from downlink connection", "error", err)
			}
			return
		}

		frames := collector.Collect(readBuf[:read])

		for _, frame := range frames {
			toUplink <- frame
		}
	}
}
