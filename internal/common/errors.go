package common

import "errors"

var (
	ErrUplinkConnectorAlreadyRunning = errors.New("uplink connector is already running")
	ErrUplinkIsAlreadyRunning        = errors.New("uplink is already running")
	ErrDownlinkIsAlreadyRunning      = errors.New("downlink is already running")
)
