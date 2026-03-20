package uhttp

import (
	"fmt"
	"net/url"
	"time"

	"github.com/Rikonardo/meshmud/internal/common"
	"github.com/samber/lo"
)

type UplinkHTTPConfig struct {
	common.UplinkBaseConfig

	URL                   string         `toml:"url"`
	RequestTimeout        *time.Duration `toml:"request_timeout"`
	DisableHTTPSCertCheck bool           `toml:"disable_https_cert_check"`

	urlParsed *url.URL
}

func (c *UplinkHTTPConfig) insertDefaults() {
	if c.RequestTimeout == nil {
		c.RequestTimeout = lo.ToPtr(5 * time.Second)
	}
}

func (c *UplinkHTTPConfig) Prepare() error {
	c.insertDefaults()

	if err := c.UplinkBaseConfig.Prepare(); err != nil {
		return err
	}

	if c.URL == "" {
		return fmt.Errorf("`url` is required")
	}

	urlParsed, err := url.Parse(c.URL)
	if err != nil {
		return fmt.Errorf("invalid `url`: %w", err)
	}

	c.urlParsed = urlParsed

	return nil
}

func (c *UplinkHTTPConfig) GetName() string {
	return fmt.Sprintf("http>>%s(%s)", c.ID, lo.Ternary(c.urlParsed != nil, c.urlParsed.String(), "..."))
}
