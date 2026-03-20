package dhttp

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Rikonardo/meshmud/internal/common"
	"gopkg.in/fifo.v0"
)

type DownlinkHTTPListener struct {
	logger     *slog.Logger
	config     *DownlinkHTTPConfig
	uplink     *common.Uplink
	running    atomic.Bool
	runContext context.Context

	connectionMutex          sync.Mutex
	connectionActive         bool
	connectionSink           chan<- *common.Frame
	connectionCloseNotify    chan struct{}
	connectionBufferedFrames *fifo.Queue[*common.Frame]
	connectionTimeoutTimer   *time.Timer

	lastSentFrame *common.Frame
}

func NewDownlinkHTTP(logger *slog.Logger, config *DownlinkHTTPConfig, uplink *common.Uplink) *DownlinkHTTPListener {
	return &DownlinkHTTPListener{
		logger: logger,
		config: config,
		uplink: uplink,
	}
}

func (l *DownlinkHTTPListener) Run(ctx context.Context) error {
	if !l.running.CompareAndSwap(false, true) {
		return common.ErrDownlinkIsAlreadyRunning
	}

	ln, err := net.ListenTCP("tcp", l.config.addressParsed)
	if err != nil {
		l.running.Store(false)
		return err
	}

	l.runContext = ctx

	mux := http.NewServeMux()
	mux.HandleFunc("/", l.rootHandler)
	mux.HandleFunc("/api/v1/toradio", l.toRadioHandler)
	mux.HandleFunc("/api/v1/fromradio", l.fromRadioHandler)

	srv := &http.Server{
		Handler: mux,
		BaseContext: func(listener net.Listener) context.Context {
			return ctx
		},
	}

	go func() {
		err := srv.Serve(ln)
		if err != nil {
			if !errors.Is(err, http.ErrServerClosed) {
				l.logger.Warn("HTTP server error", "error", err)
			}
			return
		}
	}()

	go func() {
		<-ctx.Done()
		_ = ln.Close()
		_ = srv.Close()
	}()

	return nil
}

func (l *DownlinkHTTPListener) rootHandler(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Content-Type", "text/plain")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

	l.connectionMutex.Lock()
	defer l.connectionMutex.Unlock()

	if l.ensureConn(req.RemoteAddr) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("I'm alive!"))
	} else {
		http.Error(w, "Uplink is disconnected", http.StatusServiceUnavailable)
	}
}

func (l *DownlinkHTTPListener) toRadioHandler(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "PUT, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

	if req.Method != http.MethodPut {
		if req.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}

		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	l.connectionMutex.Lock()
	defer l.connectionMutex.Unlock()

	if !l.ensureConn(req.RemoteAddr) {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}

	all, err := io.ReadAll(req.Body)
	if err != nil {
		l.logger.Warn("error reading request body", "error", err)
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	w.WriteHeader(http.StatusOK)

	frame := common.NewPBOnlyFrame(all)

	select {
	case <-l.connectionCloseNotify:
		return
	case <-l.runContext.Done():
		return
	case l.connectionSink <- frame:
	}
}

func (l *DownlinkHTTPListener) fromRadioHandler(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

	if req.Method != http.MethodGet {
		if req.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}

		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	l.connectionMutex.Lock()

	if !l.ensureConn(req.RemoteAddr) {
		w.WriteHeader(http.StatusServiceUnavailable)
		l.connectionMutex.Unlock()
		return
	}

	w.Header().Set("Content-Type", "application/x-protobuf")

	all := req.URL.Query().Get("all") == "true"

	var framesToSend []*common.Frame

	for {
		packet, err := l.connectionBufferedFrames.TryDequeue()
		if err != nil {
			if !errors.Is(err, fifo.ErrQueueEmpty) {
				l.logger.Warn("error dequeuing frame", "error", err)
			}
			break
		}

		framesToSend = append(framesToSend, packet)

		if !all {
			break
		}
	}

	if l.config.MeshPacketDedupe && len(framesToSend) > 0 {
		l.lastSentFrame = framesToSend[len(framesToSend)-1]
	}

	l.connectionMutex.Unlock() // release the lock before writing the response, so we don't wait for IO

	for _, frame := range framesToSend {
		_, err := frame.WriteToNoHeader(w)
		if err != nil {
			l.logger.Warn("error writing frame to response", "error", err)
			return
		}
	}
}

// must be called with connectionMutex locked
func (l *DownlinkHTTPListener) ensureConn(remoteAddr string) bool {
	if l.connectionActive {
		l.connectionTimeoutTimer.Reset(*l.config.PollingTimeout)
		return true
	}

	toUplink := make(chan *common.Frame)

	fromUplink, ok := l.uplink.AttachClient(
		l.logger.With("remote-addr", remoteAddr),
		toUplink,
		l.config.MeshPacketBuffer,
		l.lastSentFrame,
	)
	if !ok {
		l.logger.Warn("rejecting downlink connection: uplink is not accepting clients")
		return false
	}

	closeNotify := make(chan struct{})
	timer := time.NewTimer(*l.config.PollingTimeout)

	l.connectionActive = true
	l.connectionSink = toUplink
	l.connectionCloseNotify = closeNotify
	l.connectionBufferedFrames = fifo.New[*common.Frame](256)
	l.connectionTimeoutTimer = timer

	go func() {
		defer func() {
			close(closeNotify)

			l.connectionMutex.Lock()

			close(toUplink)
			l.connectionActive = false
			l.connectionSink = nil
			l.connectionBufferedFrames = nil
			l.connectionTimeoutTimer.Stop()
			l.connectionTimeoutTimer = nil

			l.connectionMutex.Unlock()
		}()

		for {
			select {
			case <-l.runContext.Done():
				return
			case frame, ok := <-fromUplink:
				if !ok {
					return
				}
				l.connectionMutex.Lock()
				err := l.connectionBufferedFrames.TryEnqueue(frame)
				if err != nil {
					l.logger.Warn("failed to enqueue frame", "error", err)
					return
				}
				l.connectionMutex.Unlock()
			case <-timer.C:
				return
			}
		}
	}()

	return true
}
