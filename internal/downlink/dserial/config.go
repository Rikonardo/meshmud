package dserial

import (
	"fmt"
	"time"

	"github.com/Rikonardo/meshmud/internal/common"
	"github.com/samber/lo"
	"go.bug.st/serial"
)

type DownlinkSerialConfig struct {
	common.DownlinkBaseConfig

	Device            string         `toml:"device"`
	BaudRate          *int           `toml:"baud_rate"`
	DataBits          *int           `toml:"data_bits"`
	Parity            string         `toml:"parity"`
	StopBits          string         `toml:"stop_bits"`
	ReconnectInterval *time.Duration `toml:"reconnect_interval"`

	parsedParity   serial.Parity   `toml:"-"`
	parsedStopBits serial.StopBits `toml:"-"`
}

func (c *DownlinkSerialConfig) insertDefaults() {
	if c.BaudRate == nil {
		c.BaudRate = lo.ToPtr(115200)
	}

	if c.DataBits == nil {
		c.DataBits = lo.ToPtr(8)
	}

	if c.Parity == "" {
		c.Parity = "none"
	}

	if c.StopBits == "" {
		c.StopBits = "one"
	}

	if c.ReconnectInterval == nil {
		c.ReconnectInterval = lo.ToPtr(10 * time.Second)
	}
}

func (c *DownlinkSerialConfig) Prepare() error {
	c.insertDefaults()

	if err := c.DownlinkBaseConfig.Prepare(); err != nil {
		return err
	}

	if c.Device == "" {
		return fmt.Errorf("`device` is required")
	}

	switch c.Parity {
	case "none":
		c.parsedParity = serial.NoParity
	case "odd":
		c.parsedParity = serial.OddParity
	case "even":
		c.parsedParity = serial.EvenParity
	case "mark":
		c.parsedParity = serial.MarkParity
	case "space":
		c.parsedParity = serial.SpaceParity
	default:
		return fmt.Errorf("invalid `parity`: %s", c.Parity)
	}

	switch c.StopBits {
	case "one":
		c.parsedStopBits = serial.OneStopBit
	case "one_point_five":
		c.parsedStopBits = serial.OnePointFiveStopBits
	case "two":
		c.parsedStopBits = serial.TwoStopBits
	default:
		return fmt.Errorf("invalid `stop_bits`: %s", c.StopBits)
	}

	return nil
}

func (c *DownlinkSerialConfig) GetName() string {
	return fmt.Sprintf("serial<<%s(%s)", c.Uplink, c.Device)
}
