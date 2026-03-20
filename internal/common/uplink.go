package common

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Rikonardo/meshmud/internal/common/protobuf"
)

type UplinkConnector interface {
	Open(ctx context.Context, in chan *Frame) (out chan *Frame, err error)
}

type Uplink struct {
	logger           *slog.Logger
	config           UplinkBaseConfig
	connector        UplinkConnector
	running          atomic.Bool
	meshPacketBuffer *RingBuffer[*Frame]

	connectionMutex            sync.Mutex
	connectionActive           bool
	connectionSink             chan<- *Frame
	connectionCloseNotify      chan struct{}
	connectionAudience         map[<-chan *Frame]DownlinkAudience
	connectionAudienceSafeCopy map[<-chan *Frame]DownlinkAudience
	connectionNodeInfo         *protobuf.MyNodeInfo
}

type DownlinkAudience struct {
	sink        chan<- *Frame
	closeNotify chan struct{}
	logger      *slog.Logger
}

func NewUplink(logger *slog.Logger, config UplinkBaseConfig, connector UplinkConnector) *Uplink {
	u := &Uplink{
		logger:    logger,
		config:    config,
		connector: connector,
	}

	// packet buffer is maintained at the uplink level, even though buffer size is configured per downlink,
	// we cache the highest needed amount of packets, then send required amount to each downlink upon connection
	if config.MeshPacketBuffer > 0 {
		u.meshPacketBuffer = NewRingBuffer[*Frame](config.MeshPacketBuffer)
	}

	return u
}

func (u *Uplink) Run(ctx context.Context) error {
	if !u.running.CompareAndSwap(false, true) {
		return ErrUplinkIsAlreadyRunning
	}

	go func() {
		for {
			toConnector := make(chan *Frame, 64)
			fromConnector, err := u.connector.Open(ctx, toConnector)
			if err != nil {
				u.logger.Error("failed to open uplink connection", "error", err)
			} else {
				u.handleUplinkConnection(toConnector, fromConnector)
			}

			select {
			case <-ctx.Done():
				return
			case <-time.After(*u.config.ReconnectInterval):
			}
		}
	}()

	return nil
}

func (u *Uplink) handleUplinkConnection(toConnector chan *Frame, fromConnector chan *Frame) {
	closeNotify := make(chan struct{})

	if u.meshPacketBuffer != nil {
		u.meshPacketBuffer.Reset()
	}

	u.connectionMutex.Lock()
	u.connectionActive = true
	u.connectionSink = toConnector
	u.connectionCloseNotify = closeNotify
	u.connectionAudience = make(map[<-chan *Frame]DownlinkAudience)
	u.connectionMutex.Unlock()

	if u.config.RequestConfig { // send a config request upon connection, to retrieve basic node info
		go func() {
			wantConfig := protobuf.WantConfig()
			frame := NewPBOnlyFrame(wantConfig)

			select {
			case toConnector <- frame:
				u.logger.Info("sent config request frame")
			case <-closeNotify:
				return
			}
		}()
	}

	defer func() {
		u.connectionMutex.Lock()
		u.connectionActive = false
		close(closeNotify)
		for _, audience := range u.connectionAudience {
			close(audience.sink)
		}
		u.connectionCloseNotify = nil
		u.connectionAudience = nil
		u.connectionAudienceSafeCopy = nil
		u.connectionSink = nil
		u.connectionMutex.Unlock()
		u.connectionNodeInfo = nil
	}()

	for frame := range fromConnector {
		u.connectionMutex.Lock()
		audiences := u.connectionAudienceSafeCopy
		hasNodeInfo := u.connectionNodeInfo != nil
		u.connectionMutex.Unlock()

		if !hasNodeInfo || u.meshPacketBuffer != nil { // attempt extracting some packet info if needed for enabled features
			data, err := frame.ParseFromRadio()
			if err == nil {
				if !hasNodeInfo && data.MyNodeInfo != nil {
					u.connectionMutex.Lock()
					u.connectionNodeInfo = data.MyNodeInfo
					u.connectionMutex.Unlock()
				}

				if u.meshPacketBuffer != nil && data.MeshPacket != nil {
					u.meshPacketBuffer.Add(frame)
				}
			}
		}

		for audienceChan, audience := range audiences {
			select {
			case <-audience.closeNotify:
				u.handleAudienceDisconnect(audienceChan)
			case audience.sink <- frame:
			default:
				audience.logger.Warn("dropped frame: downlink buffer is full")
			}
		}
	}
}

func (u *Uplink) handleAudienceDisconnect(audienceChan <-chan *Frame) {
	u.connectionMutex.Lock()
	defer u.connectionMutex.Unlock()

	close(u.connectionAudience[audienceChan].sink)
	delete(u.connectionAudience, audienceChan)

	u.updateAudienceSafeCopy()
}

// must be called with connectionMutex locked
func (u *Uplink) updateAudienceSafeCopy() {
	u.connectionAudienceSafeCopy = make(map[<-chan *Frame]DownlinkAudience, len(u.connectionAudience))

	for k, v := range u.connectionAudience {
		u.connectionAudienceSafeCopy[k] = v
	}
}

func (u *Uplink) AttachClient(
	downlinkLogger *slog.Logger,
	in chan *Frame,
	sendBufferedPackets int,
	lastSentFrame *Frame,
) (out chan *Frame, ok bool) {
	if !u.running.Load() {
		return nil, false
	}

	u.connectionMutex.Lock()
	defer u.connectionMutex.Unlock()

	if !u.connectionActive {
		return nil, false
	}

	toAudience := make(chan *Frame, sendBufferedPackets+256) // larger buffer to avoid dropping frames

	if u.meshPacketBuffer != nil && sendBufferedPackets > 0 {
		packets := u.meshPacketBuffer.GetLastN(sendBufferedPackets)

		if lastSentFrame != nil {
			for i := len(packets) - 1; i >= 0; i-- {
				if packets[i] == lastSentFrame {
					packets = packets[i+1:]
					break
				}
			}
		}

		for _, frame := range packets {
			toAudience <- frame // add all buffered frames to new audience
		}
	}

	closeNotify := make(chan struct{})

	globalCloseNotify := u.connectionCloseNotify
	globalSink := u.connectionSink

	u.connectionAudience[in] = DownlinkAudience{
		sink:        toAudience,
		closeNotify: closeNotify,
		logger:      downlinkLogger,
	}

	u.updateAudienceSafeCopy()

	downlinkLogger.Info("downlink attached")

	go func() {
		defer func() {
			close(closeNotify)
			downlinkLogger.Info("downlink detached")
		}()

		for {
			select {
			case <-globalCloseNotify:
				return
			case frame, ok := <-in:
				if !ok {
					return
				}
				select {
				case globalSink <- frame:
				case <-globalCloseNotify:
					return
				}
			}
		}
	}()

	return toAudience, true
}

func (u *Uplink) GetNodeInfo() *protobuf.MyNodeInfo {
	u.connectionMutex.Lock()
	defer u.connectionMutex.Unlock()

	if !u.connectionActive {
		return nil
	}

	return u.connectionNodeInfo
}
