package userial

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"sync/atomic"

	"github.com/Rikonardo/meshmud/internal/common"
	"go.bug.st/serial"
)

type UplinkSerialConnector struct {
	logger    *slog.Logger
	config    *UplinkSerialConfig
	collector *common.FrameCollector
	running   atomic.Bool
}

func NewUplinkSerial(logger *slog.Logger, config *UplinkSerialConfig) *UplinkSerialConnector {
	return &UplinkSerialConnector{
		logger:    logger,
		config:    config,
		collector: common.NewFrameCollector(logger),
	}
}

func (c *UplinkSerialConnector) Open(_ context.Context, in chan *common.Frame) (out chan *common.Frame, err error) {
	if !c.running.CompareAndSwap(false, true) {
		return nil, common.ErrUplinkConnectorAlreadyRunning
	}

	c.collector.Reset()

	mode := &serial.Mode{
		BaudRate: *c.config.BaudRate,
		DataBits: *c.config.DataBits,
		Parity:   c.config.parsedParity,
		StopBits: c.config.parsedStopBits,
	}

	port, err := serial.Open(c.config.Device, mode)
	if err != nil {
		c.running.Store(false)
		return nil, err
	}

	c.logger.Info("serial port opened successfully")

	out = make(chan *common.Frame)

	go func() {
		defer func() {
			close(out)
			_ = port.Close()
			c.running.Store(false)
		}()

		var readBuf [1024]byte

		for {
			read, err := port.Read(readBuf[:])
			if err != nil {
				if !errors.Is(err, net.ErrClosed) {
					c.logger.With("error", err).Warn("error reading from serial uplink")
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
			c.logger.Info("shutting down serial uplink")
			_ = port.Close()
		}()

		for frame := range in {
			_, err := frame.WriteTo(port)
			if err != nil {
				if !errors.Is(err, net.ErrClosed) {
					c.logger.With("error", err).Warn("error writing to serial uplink")
				}
				return
			}
		}
	}()

	return out, nil
}
