package start_daemon

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"

	"github.com/Rikonardo/meshmud/internal/common"
	"github.com/Rikonardo/meshmud/internal/downlink/dhttp"
	"github.com/Rikonardo/meshmud/internal/downlink/dserial"
	"github.com/Rikonardo/meshmud/internal/downlink/dtcp"
	"github.com/Rikonardo/meshmud/internal/uplink/uhttp"
	"github.com/Rikonardo/meshmud/internal/uplink/userial"
	"github.com/Rikonardo/meshmud/internal/uplink/utcp"
	"github.com/samber/lo"
)

type ContextRunnable interface {
	Run(ctx context.Context) error
}

func StartDaemon() int {
	configPath := flag.String("config", "./config.toml", "path to config toml file")

	flag.CommandLine.Usage = func() {
		_, _ = fmt.Fprintf(flag.CommandLine.Output(), "Usage of %s %s:\n", os.Args[0], "start-daemon")
		flag.PrintDefaults()
	}

	err := flag.CommandLine.Parse(os.Args[2:])
	if err != nil {
		return 0
	}

	fullConfigPath, err := filepath.Abs(*configPath)
	if err != nil {
		slog.With("error", err).Error("error resolving config path")
		return 1
	}

	config, err := LoadConfigFile(fullConfigPath)
	if err != nil {
		slog.With("error", err).Error("error loading config file")
		return 1
	}

	forceRequestConfigIDs := make(map[string]struct{})
	maxMeshPacketBuffer := make(map[string]int)

	for _, tcpDownlink := range config.Downlink.TCP {
		if tcpDownlink.Advertise {
			forceRequestConfigIDs[tcpDownlink.Uplink] = struct{}{}
		}

		if tcpDownlink.MeshPacketBuffer > 0 {
			current, _ := maxMeshPacketBuffer[tcpDownlink.Uplink]

			if tcpDownlink.MeshPacketBuffer > current {
				maxMeshPacketBuffer[tcpDownlink.Uplink] = tcpDownlink.MeshPacketBuffer
			}
		}
	}

	uplinks := make(map[string]lo.Tuple2[*common.Uplink, string])
	downlinks := make([]lo.Tuple2[ContextRunnable, string], 0)
	ok := true

	ok = ok && configureUplink(uplinks, forceRequestConfigIDs, maxMeshPacketBuffer, config.Uplink.TCP, utcp.NewUplinkTCP)
	ok = ok && configureUplink(uplinks, forceRequestConfigIDs, maxMeshPacketBuffer, config.Uplink.HTTP, uhttp.NewUplinkHTTP)
	ok = ok && configureUplink(uplinks, forceRequestConfigIDs, maxMeshPacketBuffer, config.Uplink.Serial, userial.NewUplinkSerial)

	ok = ok && configureDownlink(uplinks, &downlinks, config.Downlink.TCP, dtcp.NewDownlinkTCP)
	ok = ok && configureDownlink(uplinks, &downlinks, config.Downlink.HTTP, dhttp.NewDownlinkHTTP)
	ok = ok && configureDownlink(uplinks, &downlinks, config.Downlink.Serial, dserial.NewDownlinkSerial)

	if !ok {
		return 1
	}

	globalCtx, cancel := context.WithCancel(context.Background())
	defer cancel()

	setupSafeShutdown(cancel)

	slog.Info("starting downlinks...")

	for _, downlink := range downlinks {
		err = downlink.A.Run(globalCtx)
		if err != nil {
			slog.With("downlink", downlink.B, "error", err).Error("error starting downlink")
			return 1
		}

		slog.With("downlink", downlink.B).Info("downlink started")
	}

	slog.Info("starting uplinks...")

	for _, uplink := range uplinks {
		err = uplink.A.Run(globalCtx)
		if err != nil {
			slog.With("uplink", uplink.B, "error", err).Error("error starting uplink")
			return 1
		}

		slog.With("uplink", uplink.B).Info("uplink started")
	}

	slog.Info("startup successful")

	<-globalCtx.Done()

	return 0
}

type DownlinkConfig interface {
	Prepare() error
	GetName() string
	GetDownlinkBaseConfig() *common.DownlinkBaseConfig
}

type UplinkConfig interface {
	Prepare() error
	GetName() string
	GetUplinkBaseConfig() *common.UplinkBaseConfig
}

func configureUplink[T UplinkConfig, C common.UplinkConnector](
	uplinks map[string]lo.Tuple2[*common.Uplink, string],
	forceRequestConfigIDs map[string]struct{},
	maxMeshPacketBuffer map[string]int,
	configs []T,
	constructor func(logger *slog.Logger, config T) C,
) bool {
	for _, config := range configs {
		baseConfig := config.GetUplinkBaseConfig()

		if _, forceRequestConfig := forceRequestConfigIDs[baseConfig.ID]; forceRequestConfig {
			baseConfig.RequestConfig = true
		}

		if maxBuffer, hasMaxBuffer := maxMeshPacketBuffer[baseConfig.ID]; hasMaxBuffer {
			baseConfig.MeshPacketBuffer = maxBuffer
		}

		err := config.Prepare()
		if err != nil {
			slog.With("uplink", config.GetName(), "error", err).Error("error processing uplink config")
			return false
		}

		name := config.GetName()
		logger := slog.With("uplink", name)

		if _, exists := uplinks[baseConfig.ID]; exists {
			logger.Error("cannot register multiple uplinks with the same id")
			return false
		}

		uplinks[baseConfig.ID] = lo.T2(
			common.NewUplink(logger, *baseConfig, constructor(logger, config)),
			name,
		)
	}

	return true
}

func configureDownlink[T DownlinkConfig, C ContextRunnable](
	uplinks map[string]lo.Tuple2[*common.Uplink, string],
	downlinks *[]lo.Tuple2[ContextRunnable, string],
	configs []T,
	constructor func(logger *slog.Logger, config T, uplink *common.Uplink) C,
) bool {
	for _, config := range configs {
		baseConfig := config.GetDownlinkBaseConfig()

		err := config.Prepare()
		if err != nil {
			slog.With("downlink", config.GetName(), "error", err).Error("error processing downlink config")
			return false
		}

		name := config.GetName()
		logger := slog.With("downlink", name)

		uplink, exists := uplinks[baseConfig.Uplink]
		if !exists {
			logger.Error("cannot find uplink with specified id")
			return false
		}

		logger = logger.With("to-uplink", uplink.B)

		*downlinks = append(*downlinks, lo.T2[ContextRunnable, string](
			constructor(logger, config, uplink.A),
			name,
		))
	}

	return true
}

func setupSafeShutdown(cancel context.CancelFunc) {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)

	var once sync.Once
	go func() {
		sig := <-signals
		slog.Info("shutting down...", "signal", sig)
		once.Do(cancel)
		signal.Stop(signals)
		close(signals)
	}()
}
