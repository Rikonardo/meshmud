package dhttp

import (
	"fmt"
	"net"
	"time"

	"github.com/Rikonardo/meshmud/internal/common"
	"github.com/samber/lo"
)

type DownlinkHTTPConfig struct {
	common.DownlinkBaseConfig

	Address        string         `toml:"address"`
	PollingTimeout *time.Duration `toml:"polling_timeout"`

	addressParsed *net.TCPAddr
}

func (c *DownlinkHTTPConfig) insertDefaults() {
	if c.PollingTimeout == nil {
		c.PollingTimeout = lo.ToPtr(10 * time.Second)
	}
}

func (c *DownlinkHTTPConfig) Prepare() error {
	c.insertDefaults()

	if err := c.DownlinkBaseConfig.Prepare(); err != nil {
		return err
	}

	if c.Address == "" {
		return fmt.Errorf("`address` is required")
	}

	addr, err := net.ResolveTCPAddr("tcp", c.Address)
	if err != nil {
		return fmt.Errorf("invalid `address`: %w", err)
	}

	c.addressParsed = addr

	return nil
}

func (c *DownlinkHTTPConfig) GetName() string {
	return fmt.Sprintf("http<<%s(%s)", c.Uplink, lo.Ternary(c.addressParsed != nil, c.addressParsed.String(), "..."))
}
