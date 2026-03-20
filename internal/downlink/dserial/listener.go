package dserial

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"sync/atomic"
	"time"

	"github.com/Rikonardo/meshmud/internal/common"
	"go.bug.st/serial"
)

type DownlinkSerialListener struct {
	logger  *slog.Logger
	config  *DownlinkSerialConfig
	uplink  *common.Uplink
	running atomic.Bool

	lastSentFrame *common.Frame
}

func NewDownlinkSerial(logger *slog.Logger, config *DownlinkSerialConfig, uplink *common.Uplink) *DownlinkSerialListener {
	return &DownlinkSerialListener{
		logger: logger,
		config: config,
		uplink: uplink,
	}
}

func (l *DownlinkSerialListener) Run(ctx context.Context) error {
	if !l.running.CompareAndSwap(false, true) {
		return common.ErrDownlinkIsAlreadyRunning
	}

	go func() {
		defer func() {
			l.running.Store(false)
		}()

		for {
			mode := &serial.Mode{
				BaudRate: *l.config.BaudRate,
				DataBits: *l.config.DataBits,
				Parity:   l.config.parsedParity,
				StopBits: l.config.parsedStopBits,
			}

			port, err := serial.Open(l.config.Device, mode)
			if err != nil {
				l.logger.Warn("error opening serial port", "error", err)
			} else {
				l.handlePort(ctx, port)
				_ = port.Close()
			}

			select {
			case <-ctx.Done():
				return
			case <-time.After(*l.config.ReconnectInterval):
			}
		}
	}()

	return nil
}

func (l *DownlinkSerialListener) handlePort(ctx context.Context, p serial.Port) {
	toUplink := make(chan *common.Frame)

	defer close(toUplink)

	fromUplink, ok := l.uplink.AttachClient(
		l.logger,
		toUplink,
		l.config.MeshPacketBuffer,
		l.lastSentFrame,
	)
	if !ok {
		l.logger.Warn("failed to start serial downlink: uplink is not accepting clients")
		return
	}

	go func() {
		defer func() {
			_ = p.Close() // signal the other goroutine to stop
		}()

		for {
			select {
			case <-ctx.Done():
				return
			case frame, ok := <-fromUplink:
				if !ok {
					return
				}

				_, err := frame.WriteTo(p)
				if err != nil {
					if !errors.Is(err, net.ErrClosed) {
						l.logger.Warn("error writing to serial downlink", "error", err)
					}
					return
				}

				if l.config.MeshPacketDedupe {
					l.lastSentFrame = frame
				}
			}
		}
	}()

	collector := common.NewFrameCollector(l.logger)

	var readBuf [1024]byte

	for {
		read, err := p.Read(readBuf[:])
		if err != nil {
			if !errors.Is(err, net.ErrClosed) {
				l.logger.Warn("error reading from serial downlink", "error", err)
			}
			return
		}

		frames := collector.Collect(readBuf[:read])

		for _, frame := range frames {
			toUplink <- frame
		}
	}
}
