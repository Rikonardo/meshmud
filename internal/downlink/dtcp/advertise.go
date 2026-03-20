package dtcp

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/Rikonardo/meshmud/internal/common"
	"github.com/Rikonardo/meshmud/internal/common/mdns"
	"github.com/samber/lo"
)

func advertiseDownlink(
	ctx context.Context,
	uplink *common.Uplink,
	logger *slog.Logger,
	advertiseShortname string,
	advertiseHostname string,
	advertisePort uint16,
) {
	var adv mdns.Advertiser
	var err error

	failedAttempts := 0

	if advertiseShortname == "" {
		advertiseShortname = "virt"
	}

	for {
		select {
		case <-ctx.Done():
			if adv != nil {
				adv.Shutdown()
			}
			return
		case <-time.After(lo.Ternary(adv == nil, 1*time.Second, 30*time.Second)):
			info := uplink.GetNodeInfo()

			if adv != nil && info == nil {
				adv.Shutdown()
				adv = nil
				failedAttempts = 0
				logger.Info("stopped mDNS advertiser")
			} else if adv == nil && info != nil {
				if failedAttempts >= 3 {
					continue
				}

				id := fmt.Sprintf("%08x", info.MyNodeNum)

				hostname := advertiseHostname
				if hostname == "" {
					hostname = fmt.Sprintf("meshmud-%s", id[4:])
				}

				adv, err = mdns.Advertise(hostname, advertisePort, []string{
					fmt.Sprintf("shortname=%s", advertiseShortname),
					fmt.Sprintf("id=!%s", id),
					fmt.Sprintf("pio_env=%s", info.PioEnv),
				})
				if err != nil {
					logger.Warn("failed to start mDNS advertiser", "error", err)
					failedAttempts++
				} else {
					logger.Info("started mDNS advertiser", "hostname", hostname, "shortname", advertiseShortname, "id", id)
				}
			}
		}
	}
}
