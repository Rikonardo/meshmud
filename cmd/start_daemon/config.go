package start_daemon

import (
	"os"

	"github.com/BurntSushi/toml"
	"github.com/Rikonardo/meshmud/internal/downlink/dhttp"
	"github.com/Rikonardo/meshmud/internal/downlink/dserial"
	"github.com/Rikonardo/meshmud/internal/downlink/dtcp"
	"github.com/Rikonardo/meshmud/internal/uplink/uhttp"
	"github.com/Rikonardo/meshmud/internal/uplink/userial"
	"github.com/Rikonardo/meshmud/internal/uplink/utcp"
)

type Config struct {
	Uplink struct {
		TCP    []*utcp.UplinkTCPConfig       `toml:"tcp"`
		HTTP   []*uhttp.UplinkHTTPConfig     `toml:"http"`
		Serial []*userial.UplinkSerialConfig `toml:"serial"`
	} `toml:"uplink"`
	Downlink struct {
		TCP    []*dtcp.DownlinkTCPConfig       `toml:"tcp"`
		HTTP   []*dhttp.DownlinkHTTPConfig     `toml:"http"`
		Serial []*dserial.DownlinkSerialConfig `toml:"serial"`
	} `toml:"downlink"`
}

func LoadConfigFile(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var config Config

	if _, err := toml.Decode(string(data), &config); err != nil {
		return nil, err
	}

	return &config, nil
}
