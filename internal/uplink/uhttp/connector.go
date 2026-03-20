package uhttp

import (
	"bytes"
	"context"
	"crypto/tls"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Rikonardo/meshmud/internal/common"
	"github.com/samber/lo"
)

type UplinkHTTPConnector struct {
	logger       *slog.Logger
	config       *UplinkHTTPConfig
	running      atomic.Bool
	toRadioURL   url.URL
	fromRadioURL url.URL
	client       *http.Client
}

func NewUplinkHTTP(logger *slog.Logger, config *UplinkHTTPConfig) *UplinkHTTPConnector {
	toRadioURL := *config.urlParsed
	fromRadioURL := *config.urlParsed

	toRadioURL.Path = strings.ReplaceAll(toRadioURL.Path+"/api/v1/toradio", "//", "/")
	fromRadioURL.Path = strings.ReplaceAll(fromRadioURL.Path+"/api/v1/fromradio", "//", "/")

	query := fromRadioURL.Query()
	query.Set("all", "false")
	fromRadioURL.RawQuery = query.Encode()

	client := &http.Client{
		Timeout: *config.RequestTimeout,
	}

	if config.DisableHTTPSCertCheck {
		client.Transport = &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		}
	}

	return &UplinkHTTPConnector{
		logger:       logger,
		config:       config,
		toRadioURL:   toRadioURL,
		fromRadioURL: fromRadioURL,
		client:       client,
	}
}

func (c *UplinkHTTPConnector) Open(ctx context.Context, in chan *common.Frame) (out chan *common.Frame, err error) {
	if !c.running.CompareAndSwap(false, true) {
		return nil, common.ErrUplinkConnectorAlreadyRunning
	}

	res, err := c.client.Do(lo.ToPtr(http.Request{
		URL:    &c.fromRadioURL,
		Method: http.MethodGet,
	}).WithContext(ctx))
	if err != nil {
		c.running.Store(false)
		return nil, err
	}

	body, err := io.ReadAll(res.Body)
	if err != nil {
		c.running.Store(false)
		_ = res.Body.Close()
		return nil, err
	}
	
	_ = res.Body.Close()

	var firstFrame *common.Frame
	if len(body) > 0 {
		firstFrame = common.NewPBOnlyFrame(body)
	}

	out = make(chan *common.Frame, 1)
	closeNotify := make(chan struct{})
	backCloseNotify := make(chan struct{})

	go func() {
		defer func() {
			close(backCloseNotify)
			close(out)
			c.running.Store(false)
		}()

		if firstFrame != nil {
			out <- firstFrame
		}

		for {
			select {
			case <-closeNotify:
				return
			case <-time.After(3 * time.Second):
			}

			for {
				res, err := c.client.Do(lo.ToPtr(http.Request{
					URL:    &c.fromRadioURL,
					Method: http.MethodGet,
				}).WithContext(ctx))
				if err != nil {
					c.logger.Warn("failed to fetch http frame from radio", "error", err)
					return
				}

				body, err := io.ReadAll(res.Body)
				if err != nil {
					c.logger.Warn("failed to fetch http frame from radio", "error", err)
					_ = res.Body.Close()
					return
				}

				_ = res.Body.Close()

				if len(body) == 0 {
					break
				}

				frame := common.NewPBOnlyFrame(body)
				out <- frame
			}
		}
	}()

	go func() {
		defer func() {
			close(closeNotify)
		}()

		for {
			select {
			case <-backCloseNotify:
				return
			case frame, ok := <-in:
				if !ok {
					return
				}

				packetBuffer := new(bytes.Buffer)
				_, _ = frame.WriteToNoHeader(packetBuffer)

				res, err := c.client.Do(lo.ToPtr(http.Request{
					URL:    &c.toRadioURL,
					Method: http.MethodPut,
					Body:   io.NopCloser(packetBuffer),
					Header: http.Header{
						"Content-Type": []string{"application/x-protobuf"},
					},
					ContentLength: int64(packetBuffer.Len()),
				}).WithContext(ctx))
				if err != nil {
					c.logger.Warn("failed to send http frame to radio", "error", err)
					return
				}

				_ = res.Body.Close()
			}
		}
	}()

	return out, nil
}
