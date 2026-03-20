package mdns

import (
	"fmt"

	"github.com/godbus/dbus/v5"
	"github.com/grandcat/zeroconf"
	"github.com/holoplot/go-avahi"
)

type Advertiser interface {
	Shutdown()
}

// avahiAdvertiser uses D-Bus to publish via avahi-daemon
type avahiAdvertiser struct {
	server *avahi.Server
	eg     *avahi.EntryGroup
}

func (a *avahiAdvertiser) Shutdown() {
	_ = a.eg.Reset()
	a.server.EntryGroupFree(a.eg)
	a.server.Close()
}

// zeroconfAdvertiser wraps grandcat/zeroconf
type zeroconfAdvertiser struct {
	server *zeroconf.Server
}

func (z *zeroconfAdvertiser) Shutdown() {
	z.server.Shutdown()
}

// Advertise tries to publish the given service via mDNS. Uses avahi D-Bus if available, otherwise falls back to zeroconf.
func Advertise(name string, port uint16, txt []string) (Advertiser, error) {
	// Try avahi D-Bus first
	if adv, err := advertiseViaAvahi(name, port, txt); err == nil {
		return adv, nil
	}

	// Fall back to zeroconf
	return advertiseViaZeroconf(name, port, txt)
}

func advertiseViaAvahi(name string, port uint16, txt []string) (Advertiser, error) {
	conn, err := dbus.SystemBus()
	if err != nil {
		return nil, fmt.Errorf("dbus unavailable: %w", err)
	}

	server, err := avahi.ServerNew(conn)
	if err != nil {
		return nil, fmt.Errorf("avahi server unavailable: %w", err)
	}

	eg, err := server.EntryGroupNew()
	if err != nil {
		return nil, fmt.Errorf("avahi EntryGroupNew: %w", err)
	}

	fqdn, err := server.GetHostNameFqdn()
	if err != nil {
		return nil, fmt.Errorf("avahi GetHostNameFqdn: %w", err)
	}

	var txtRecords [][]byte
	for _, t := range txt {
		txtRecords = append(txtRecords, []byte(t))
	}

	err = eg.AddService(
		avahi.InterfaceUnspec,
		avahi.ProtoInet,
		0,
		name,
		"_meshtastic._tcp",
		"local",
		fqdn,
		port,
		txtRecords,
	)
	if err != nil {
		return nil, fmt.Errorf("avahi AddService: %w", err)
	}

	if err := eg.Commit(); err != nil {
		return nil, fmt.Errorf("avahi Commit: %w", err)
	}

	return &avahiAdvertiser{server: server, eg: eg}, nil
}

func advertiseViaZeroconf(name string, port uint16, txt []string) (Advertiser, error) {
	server, err := zeroconf.Register(name, "_meshtastic._tcp", "local.", int(port), txt, nil)
	if err != nil {
		return nil, err
	}
	return &zeroconfAdvertiser{server: server}, nil
}
