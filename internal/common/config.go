package common

import (
	"errors"
	"regexp"
	"time"

	"github.com/samber/lo"
)

var regexUplinkID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,256}$")

type UplinkBaseConfig struct {
	ID                string         `toml:"id"`
	ReconnectInterval *time.Duration `toml:"reconnect_interval"`
	RequestConfig     bool           `toml:"request_config"`

	MeshPacketBuffer int `toml:"-"` // maximum MeshPacketBuffer value across all downlinks using this uplink
}

func (c *UplinkBaseConfig) Prepare() error {
	if c.ReconnectInterval == nil {
		c.ReconnectInterval = lo.ToPtr(10 * time.Second)
	}

	if !regexUplinkID.MatchString(c.ID) {
		return errors.New("`id` must be 1-256 characters long and can only contain letters, numbers, underscores and dashes")
	}

	return nil
}

func (c *UplinkBaseConfig) GetUplinkBaseConfig() *UplinkBaseConfig {
	return c
}

type DownlinkBaseConfig struct {
	Uplink           string `toml:"uplink"`
	MeshPacketBuffer int    `toml:"mesh_packet_buffer"`
	MeshPacketDedupe bool   `toml:"mesh_packet_dedupe"`
}

func (c *DownlinkBaseConfig) Prepare() error {
	if !regexUplinkID.MatchString(c.Uplink) {
		return errors.New("`uplink` must be 1-256 characters long and can only contain letters, numbers, underscores and dashes")
	}

	if c.MeshPacketBuffer < 0 {
		return errors.New("`mesh_packet_buffer` must be greater than zero")
	}

	return nil
}

func (c *DownlinkBaseConfig) GetDownlinkBaseConfig() *DownlinkBaseConfig {
	return c
}
