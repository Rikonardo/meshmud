package dtcp

import (
	"fmt"
	"net"
	"time"

	"github.com/Rikonardo/meshmud/internal/common"
	"github.com/samber/lo"
)

type DownlinkTCPConfig struct {
	common.DownlinkBaseConfig

	Address            string         `toml:"address"`
	WriteTimeout       *time.Duration `toml:"write_timeout"`
	Advertise          bool           `toml:"advertise"`
	AdvertiseShortname string         `toml:"advertise_shortname"`
	AdvertiseHostname  string         `toml:"advertise_hostname"`

	addressParsed *net.TCPAddr
}

func (c *DownlinkTCPConfig) insertDefaults() {
	if c.WriteTimeout == nil {
		c.WriteTimeout = lo.ToPtr(10 * time.Second)
	}
}

func (c *DownlinkTCPConfig) Prepare() error {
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

func (c *DownlinkTCPConfig) GetName() string {
	return fmt.Sprintf("tcp<<%s(%s)", c.Uplink, lo.Ternary(c.addressParsed != nil, c.addressParsed.String(), "..."))
}
