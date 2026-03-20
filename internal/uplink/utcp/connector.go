package utcp

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"sync/atomic"
	"time"

	"github.com/Rikonardo/meshmud/internal/common"
)

type UplinkTCPConnector struct {
	logger    *slog.Logger
	config    *UplinkTCPConfig
	collector *common.FrameCollector
	running   atomic.Bool
}

func NewUplinkTCP(logger *slog.Logger, config *UplinkTCPConfig) *UplinkTCPConnector {
	return &UplinkTCPConnector{
		logger:    logger,
		config:    config,
		collector: common.NewFrameCollector(logger),
	}
}

func (c *UplinkTCPConnector) Open(ctx context.Context, in chan *common.Frame) (out chan *common.Frame, err error) {
	if !c.running.CompareAndSwap(false, true) {
		return nil, common.ErrUplinkConnectorAlreadyRunning
	}

	c.collector.Reset()

	c.logger.Info("attempting to connect to TCP uplink")

	dialCtx, cancel := context.WithTimeout(ctx, *c.config.ConnectionTimeout)
	defer cancel()

	dialer := net.Dialer{}
	conn, err := dialer.DialContext(dialCtx, "tcp", c.config.Address)
	if err != nil {
		c.running.Store(false)
		return nil, err
	}

	c.logger.Info("successfully connected to TCP uplink")

	out = make(chan *common.Frame)

	go func() {
		defer func() {
			close(out)
			_ = conn.Close()
			c.running.Store(false)
		}()

		var readBuf [1024]byte

		for {
			read, err := conn.Read(readBuf[:])
			if err != nil {
				if !errors.Is(err, net.ErrClosed) {
					c.logger.With("error", err).Warn("error reading from TCP uplink")
				}
				return
			}

			frames := c.collector.Collect(readBuf[:read])

			for _, frame := range frames {
				out <- frame
			}
		}
	}()

	go func() {
		defer func() {
			c.logger.Info("shutting down TCP uplink")
			_ = conn.Close()
		}()

		for frame := range in {
			_ = conn.SetWriteDeadline(time.Now().Add(*c.config.WriteTimeout))

			_, err := frame.WriteTo(conn)
			if err != nil {
				if !errors.Is(err, net.ErrClosed) {
					c.logger.With("error", err).Warn("error writing to TCP uplink")
				}
				return
			}

			_ = conn.SetWriteDeadline(time.Time{})
		}
	}()

	return out, nil
}
