package utcp

import (
	"fmt"
	"net"
	"time"

	"github.com/Rikonardo/meshmud/internal/common"
	"github.com/samber/lo"
)

type UplinkTCPConfig struct {
	common.UplinkBaseConfig

	Address           string         `toml:"address"`
	ConnectionTimeout *time.Duration `toml:"connection_timeout"`
	WriteTimeout      *time.Duration `toml:"write_timeout"`

	addressParsed net.Addr
}

func (c *UplinkTCPConfig) insertDefaults() {
	if c.ConnectionTimeout == nil {
		c.ConnectionTimeout = lo.ToPtr(5 * time.Second)
	}

	if c.WriteTimeout == nil {
		c.WriteTimeout = lo.ToPtr(10 * time.Second)
	}
}

func (c *UplinkTCPConfig) Prepare() error {
	c.insertDefaults()

	if err := c.UplinkBaseConfig.Prepare(); err != nil {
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

func (c *UplinkTCPConfig) GetName() string {
	return fmt.Sprintf("tcp>>%s(%s)", c.ID, lo.Ternary(c.addressParsed != nil, c.addressParsed.String(), "..."))
}
