//go:build linux

package manager

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/bitxeno/atvloadly/internal/log"
	"github.com/bitxeno/atvloadly/internal/model"
	"github.com/bitxeno/atvloadly/internal/utils"
	"github.com/godbus/dbus/v5"
	"github.com/holoplot/go-avahi"
)

const (
	mdnsServiceAppleMobdev2        = "_apple-mobdev2._tcp"
	mdnsServiceRemotePairing       = "_remotepairing._tcp"
	mdnsServiceRemoteManualPairing = "_remotepairing-manual-pairing._tcp"
	mdnsServiceDomain              = "local"

	// avahiRestartDelay is how long discovery waits before rebuilding its
	// browsers after the Avahi connection dropped.
	avahiRestartDelay = 5 * time.Second
)

var errAvahiRefresh = errors.New("avahi discovery refresh")

// errAvahiBrowserFreed reports that a discovery browser was freed because the
// provider dropped a dead D-Bus connection.
var errAvahiBrowserFreed = errors.New("avahi browser freed")

// avahiDaemon owns the private system-bus connection for long-lived discovery.
// Interactive scans use their own connections.
var avahiDaemon = newAvahiServerProvider()

type avahiServerProvider struct {
	mu     sync.Mutex
	server *avahi.Server
	conn   *dbus.Conn
}

func newAvahiServerProvider() *avahiServerProvider {
	return &avahiServerProvider{}
}

// get returns the shared Avahi server, reconnecting when the D-Bus connection
// has died (e.g. the system bus restarted). The returned server is owned by the
// provider and must not be closed by the caller.
func (p *avahiServerProvider) get() (*avahi.Server, error) {
	return p.getContext(context.Background())
}

func (p *avahiServerProvider) getContext(ctx context.Context) (*avahi.Server, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if p.server != nil && p.conn.Connected() {
		return p.server, nil
	}

	conn, err := dbus.ConnectSystemBus(dbus.WithContext(ctx))
	if err != nil {
		return nil, fmt.Errorf("cannot get system bus: %v", err)
	}

	// Avahi can restart without the system bus disconnecting. Its old
	// browser paths are then invalid, so retire this connection as well.
	signals := make(chan *dbus.Signal, 16)
	conn.Signal(signals)
	if err := conn.AddMatchSignalContext(ctx,
		dbus.WithMatchSender("org.freedesktop.DBus"),
		dbus.WithMatchInterface("org.freedesktop.DBus"),
		dbus.WithMatchMember("NameOwnerChanged"),
		dbus.WithMatchArg(0, "org.freedesktop.Avahi"),
	); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("watch Avahi owner: %w", err)
	}
	go watchAvahiOwner(conn, signals)

	server, err := avahi.ServerNew(conn)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("avahi new failed: %v", err)
	}

	// A bus disconnect closes go-avahi's signal channel. Stop its dispatch
	// loop immediately and wake idle browsers so discovery can reconnect.
	context.AfterFunc(conn.Context(), server.Close)
	p.server, p.conn = server, conn
	return server, nil
}

// retire interrupts outstanding calls on the connection belonging to server.
// A delayed cancellation must not close a replacement connection.
func (p *avahiServerProvider) retire(server *avahi.Server) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.server == server && p.conn != nil {
		_ = p.conn.Close()
	}
}

// watchAvahiOwner retires a connection when the daemon that owned its
// browsers disappears or is replaced. Acquiring the name initially is safe.
func watchAvahiOwner(conn *dbus.Conn, signals <-chan *dbus.Signal) {
	for {
		select {
		case <-conn.Context().Done():
			return
		case signal, ok := <-signals:
			if !ok {
				return
			}
			if signal == nil || signal.Name != "org.freedesktop.DBus.NameOwnerChanged" || signal.Sender != "org.freedesktop.DBus" || len(signal.Body) != 3 {
				continue
			}
			name, _ := signal.Body[0].(string)
			oldOwner, _ := signal.Body[1].(string)
			if name == "org.freedesktop.Avahi" && oldOwner != "" {
				_ = conn.Close()
				return
			}
		}
	}
}

// avahiAvailable returns the shared Avahi server when an Avahi daemon is
// actually reachable on this host, and an error otherwise. It is a variable so
// tests can simulate a host without Avahi.
//
// Discovery depends on the host's system D-Bus and avahi-daemon sockets
// (/var/run/dbus, /var/run/avahi-daemon). Connecting to the bus alone is not
// enough: a container may mount D-Bus while avahi-daemon is not running, in
// which case ServerNew still succeeds and the failure only shows up on the
// first call. GetAPIVersion is a cheap call that fails unless the daemon is
// present, so it detects both a missing D-Bus socket and a missing daemon.
var avahiAvailable = func(ctx context.Context) (*avahi.Server, error) {
	provider := avahiDaemon
	server, err := provider.getContext(ctx)
	if err != nil {
		return nil, err
	}
	stopRetire := context.AfterFunc(ctx, func() {
		provider.retire(server)
	})
	defer stopRetire()
	if _, err := server.GetAPIVersion(); err != nil {
		provider.retire(server)
		return nil, fmt.Errorf("avahi daemon not reachable: %w", err)
	}
	return server, nil
}

// 需要依赖socket套接字：
// /var/run/dbus
// /var/run/avahi-daemon
func (dm *DeviceManager) Start() {
	dm.mu.Lock()
	dm.ctx, dm.cancel = context.WithCancel(context.Background())
	ctx := dm.ctx
	dm.mu.Unlock()

	// Discovery needs the host's Avahi/D-Bus sockets. When they are absent — a
	// manual-IP / Tailscale deployment that reaches every device over the
	// network — retrying would only repeat "Avahi server unavailable" in the
	// logs every few seconds (issue #235). Give up until the next Start instead
	// of starting discovery at all. Manually paired devices keep working.
	//
	// Once discovery has connected, a dropped connection is retried: that is a
	// daemon restart, not a host that never had Avahi.
	connected := false
	for {
		server, err := avahiAvailable(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if !connected {
				log.Warnf("Avahi not available, mDNS discovery disabled: %v", err)
				return
			}
			log.Err(err).Msg("Avahi server unavailable")
		} else {
			if !connected {
				connected = true
				dm.startLivenessProbe(ctx)
			}

			// A browser freed because the provider dropped a dead connection
			// ends runDiscovery. Reconnect and restart discovery instead of
			// leaving the daemon permanently without device discovery.
			// Closing the discovery connection interrupts synchronous D-Bus
			// calls, including browser cleanup, when Stop cancels ctx.
			stopRetire := context.AfterFunc(ctx, func() {
				avahiDaemon.retire(server)
			})
			// Pairing checks belong to this discovery generation, not to
			// the entire manager lifetime. A disconnected browser must not
			// leave its asynchronous checks running into the next generation.
			discoveryCtx, cancelDiscovery := context.WithCancel(ctx)
			stopped := dm.runDiscovery(discoveryCtx, server)
			cancelDiscovery()
			// Fresh announcements must not inherit the previous generation's throttle.
			dm.resetDiscoveryPairingThrottle()
			stopRetire()
			// A failed browser setup can leave the bus connected. Rebuild
			// the connection as well as the browsers on the next attempt.
			avahiDaemon.retire(server)
			if ctx.Err() != nil {
				log.Info("Avahi discovery stopped")
				return
			}
			if errors.Is(stopped, errAvahiRefresh) {
				continue
			}
			log.Warnf("Avahi discovery interrupted: %v, restarting in %s", stopped, avahiRestartDelay)
		}

		// Back off so a permanently unavailable avahi-daemon cannot spin
		// the process.
		select {
		case <-ctx.Done():
			log.Info("Avahi discovery stopped")
			return
		case <-time.After(avahiRestartDelay):
		}
	}
}

// runDiscovery consumes the three device browsers until the context is
// cancelled or a browser is freed. It returns why it stopped.
func (dm *DeviceManager) runDiscovery(ctx context.Context, server *avahi.Server) error {
	// Free the browsers when discovery stops. Start retires the connection
	// before attempting another discovery generation.
	browsers := newAvahiBrowsers(server)
	defer browsers.Close()

	host, err := server.GetHostName()
	if err != nil {
		log.Err(err).Msgf("GetHostName() failed: ")
	}
	log.Debugf("GetHostName(): %s", host)

	fqdn, err := server.GetHostNameFqdn()
	if err != nil {
		log.Err(err).Msgf("GetHostNameFqdn() failed: ")
	}
	log.Debugf("GetHostNameFqdn(): %s", fqdn)

	s, err := server.GetAlternativeHostName(host)
	if err != nil {
		log.Err(err).Msgf("GetAlternativeHostName() failed: ")
	}
	log.Debugf("GetAlternativeHostName(): %s", s)

	i, err := server.GetAPIVersion()
	if err != nil {
		log.Err(err).Msgf("GetAPIVersion() failed: ")
	}
	log.Debugf("GetAPIVersion(): %v", i)

	sbAppleMobdev := browsers.newServiceBrowser(avahi.InterfaceUnspec, avahi.ProtoUnspec, mdnsServiceAppleMobdev2, mdnsServiceDomain)
	if sbAppleMobdev == nil {
		return fmt.Errorf("apple-mobdev2 browser unavailable")
	}

	sbRemotePairing := browsers.newServiceBrowser(avahi.InterfaceUnspec, avahi.ProtoUnspec, mdnsServiceRemotePairing, mdnsServiceDomain)
	if sbRemotePairing == nil {
		return fmt.Errorf("remote pairing browser unavailable")
	}

	sbRemoteManualPairing := browsers.newServiceBrowser(avahi.InterfaceUnspec, avahi.ProtoUnspec, mdnsServiceRemoteManualPairing, mdnsServiceDomain)
	if sbRemoteManualPairing == nil {
		return fmt.Errorf("remote manual pairing browser unavailable")
	}

	// Rebrowse cached services after missed announcements or failed lookups,
	// including after the host wakes. Pairing sessions keep their own context.
	refresh := time.NewTimer(time.Minute)
	defer refresh.Stop()

	log.Info("Avahi discovery started...")

	// A closed channel means the browser was freed, which happens when the
	// provider drops a dead connection. Return instead of spinning: on a
	// closed channel every receive succeeds immediately with a zero value.
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-refresh.C:
			return errAvahiRefresh
		case service, ok := <-sbAppleMobdev.AddChannel:
			if !ok {
				return errAvahiBrowserFreed
			}
			service, err := resolveService(server, service.Interface, service.Protocol, service.Name,
				service.Type, service.Domain)
			if err != nil {
				log.Err(err).Msgf("Failed to resolve service: name=%s type=%s", service.Name, service.Type)
				continue
			}
			dm.logAvahiService("[+]", service)

			macAddr := strings.Split(service.Name, "@")[0]
			name := dm.parseName(service.Host)
			// 检查是否已连接
			lockdownDevices, err := loadLockdownDevices()
			if err != nil {
				log.Err(err).Msg("loadLockdownDevices error: ")
				continue
			}
			log.Tracef("lockdown devices count >> %v", len(lockdownDevices))

			// 添加已连接设备，TODO：handshake检测是否可真实连接
			if lockdownDev, ok := lockdownDevices[macAddr]; ok {
				log.Debugf("add lockdown device >> %v", lockdownDev)
				udid := lockdownDev.Name
				device := model.Device{
					ID:          utils.Md5(udid),
					Name:        name,
					ServiceName: service.Name,
					MacAddr:     macAddr,
					IP:          service.Address,
					UDID:        udid,
					Connection:  model.DeviceConnectionLockdown,
					Status:      model.Paired,
					DiscoveryAt: time.Now(),
				}
				device.ParseDeviceClass()

				dm.SaveDevice(device)

				// Trigger device connection callback
				dm.onDeviceConnected(device)
			}
		case service, ok := <-sbAppleMobdev.RemoveChannel:
			if !ok {
				return errAvahiBrowserFreed
			}
			dm.logAvahiService("[-]", service)

			macAddr := strings.Split(service.Name, "@")[0]
			dm.DeleteDeviceByMacAddr(macAddr)
		case service, ok := <-sbRemotePairing.AddChannel:
			if !ok {
				return errAvahiBrowserFreed
			}
			service, err := resolveService(server, service.Interface, service.Protocol, service.Name,
				service.Type, service.Domain)
			if err != nil {
				log.Err(err).Msgf("Failed to resolve service: name=%s type=%s", service.Name, service.Type)
				continue
			}
			dm.logAvahiService("[+]", service)

			name := dm.parseName(service.Host)

			identifier := dm.parseTextRecordIndentifier(service.Txt)
			if identifier == "" {
				log.Warnf("Remote pairing service missing identifier: name=%s ip=%s", service.Name, service.Address)
				continue
			}

			authTag := dm.parseTextRecordAuthTag(service.Txt)
			if authTag == "" {
				log.Warnf("Remote pairing service missing auth tag: name=%s ip=%s", service.Name, service.Address)
				continue
			}

			// ItemRemove does not include TXT records, so retain the identifier
			// while this service is present. The remove path must use the same
			// identifier as the pairing check and throttle maps.
			dm.rememberRemotePairingService(service.Name, identifier)

			// The iPhone re-announces/withdraws the remote pairing service
			// every few seconds. The throttle skips duplicate events so the
			// slow find-pairing subprocess cannot stall the avahi event
			// loop (which would back up the dbus signal channel and leak
			// one goroutine per signal). Connection metadata is still
			// refreshed so a device that reconnects without a goodbye
			// reflects its new address immediately.
			if dm.checkPairingThrottle(identifier) {
				dm.updateRemotePairingDevice(service.Name, service.Address, service.Port)
				continue
			}

			// Run the slow pairing check off the event loop: the loop
			// stays responsive under event bursts, and a Remove event can
			// cancel the check (killing the plumesign subprocess) to
			// release the goroutine immediately.
			go dm.checkRemotePairingAsync(ctx, identifier, authTag, service.Name, name, service.Address, service.Port)
		case service, ok := <-sbRemotePairing.RemoveChannel:
			if !ok {
				return errAvahiBrowserFreed
			}
			dm.logAvahiService("[-]", service)
			// ItemRemove has no TXT records. Use the identifier captured from
			// ItemNew rather than the service name: checks and throttle entries
			// are keyed by identifier, not service name.
			dm.removeRemotePairingService(service.Name)
			// serviceName will change every mdns event, so we can't use serviceName to ignore duplicate
			dm.DeleteDeviceByServiceName(service.Name, model.DeviceConnectionRemote)
		case service, ok := <-sbRemoteManualPairing.AddChannel:
			if !ok {
				return errAvahiBrowserFreed
			}
			dm.logAvahiService("[+]", service)

			service, err := resolveService(server, service.Interface, service.Protocol, service.Name,
				service.Type, service.Domain)
			if err != nil {
				log.Err(err).Msgf("Failed to resolve service: name=%s type=%s", service.Name, service.Type)
				continue
			}

			name := service.Name
			if txtName := dm.parseTextRecordName(service.Txt); txtName != "" {
				name = txtName
			}
			identifier := dm.parseTextRecordIndentifier(service.Txt)
			if identifier == "" {
				log.Warnf("Remote manual pairing service missing identifier: name=%s ip=%s", service.Name, service.Address)
				continue
			}
			// use serviceName to ignore duplicate
			id := utils.Md5(service.Name)
			device := model.Device{
				ID:          id,
				Name:        name,
				ServiceName: service.Name,
				MacAddr:     "",
				IP:          service.Address,
				Port:        service.Port,
				UDID:        identifier,
				Connection:  model.DeviceConnectionRemote,
				Status:      model.Pairable,
				DiscoveryAt: time.Now(),
			}
			device.ParseDeviceClass()
			dm.SaveDevice(device)

		case service, ok := <-sbRemoteManualPairing.RemoveChannel:
			if !ok {
				return errAvahiBrowserFreed
			}
			dm.logAvahiService("[-]", service)
			dm.DeleteDeviceByServiceName(service.Name, model.DeviceConnectionRemote)
		}
	}
}

func (dm *DeviceManager) Scan() {
	// TODO: AppleTV端删除连接后，本地自动删除已连接设备
}

// avahiBrowsers tracks the avahi browsers created for one operation on the
// shared server, so all of them are freed when the operation ends.
// Per-service-type goroutines can register browsers while a scan is ending.
type avahiBrowsers struct {
	server *avahi.Server

	mu       sync.Mutex
	closed   bool
	cleanups []func()
}

func newAvahiBrowsers(server *avahi.Server) *avahiBrowsers {
	return &avahiBrowsers{server: server}
}

// create serializes browser creation with operation teardown. A closed
// operation must never allocate another browser on the shared server.
func (b *avahiBrowsers) create(factory func() func()) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return false
	}
	cleanup := factory()
	if cleanup == nil {
		return false
	}
	b.cleanups = append(b.cleanups, cleanup)
	return true
}

func (b *avahiBrowsers) newServiceBrowser(iface, protocol int32, serviceType string, domain string) *avahi.ServiceBrowser {
	var sb *avahi.ServiceBrowser
	if !b.create(func() func() {
		var err error
		sb, err = b.server.ServiceBrowserNew(iface, protocol, serviceType, domain, 0)
		if err != nil {
			log.Err(err).Msgf("ServiceBrowserNew failed for %s", serviceType)
			return nil
		}
		return func() { b.server.ServiceBrowserFree(sb) }
	}) {
		return nil
	}
	return sb
}

// Close frees every browser created for this operation. The shared server
// stays open. Close is idempotent.
func (b *avahiBrowsers) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed {
		return
	}
	b.closed = true

	for _, cleanup := range b.cleanups {
		cleanup()
	}
	b.cleanups = nil
}

// ScanServices owns its D-Bus connection and joins its workers before returning.
// Callbacks run on the workers and must return promptly.
func (dm *DeviceManager) ScanServices(ctx context.Context, callback func(serviceType string, name string, host string, address string, port uint16, txt [][]byte)) error {
	if ctx.Err() != nil {
		return nil
	}
	scanCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	conn, err := dbus.ConnectSystemBus(dbus.WithContext(scanCtx))
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}

	var server *avahi.Server
	var workers sync.WaitGroup
	defer func() {
		// Stop workers and interrupt any outstanding D-Bus calls before
		// closing the server. No worker may allocate a browser after Close.
		cancel()
		_ = conn.Close()
		workers.Wait()
		if server != nil {
			server.Close()
		}
	}()

	server, err = avahi.ServerNew(conn)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	if ctx.Err() != nil {
		return nil
	}

	typeBrowser, err := server.ServiceTypeBrowserNew(avahi.InterfaceUnspec, avahi.ProtoUnspec, mdnsServiceDomain, 0)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return fmt.Errorf("service type browser new failed: %w", err)
	}

	discoveredTypes := make(map[string]bool)

	for {
		select {
		case <-scanCtx.Done():
			return nil
		case <-conn.Context().Done():
			return nil
		case entry, ok := <-typeBrowser.AddChannel:
			if !ok {
				return nil
			}
			serviceType := entry.Type
			if serviceType == "" || discoveredTypes[serviceType] || scanCtx.Err() != nil {
				continue
			}
			discoveredTypes[serviceType] = true
			workers.Add(1)
			go func() {
				defer workers.Done()
				dm.scanServiceTypeContinuous(scanCtx, server, entry.Interface, entry.Protocol, serviceType, entry.Domain, callback)
			}()
		case _, ok := <-typeBrowser.RemoveChannel:
			if !ok {
				return nil
			}
		}
	}
}

func (dm *DeviceManager) scanServiceTypeContinuous(ctx context.Context, server *avahi.Server, iface, protocol int32, serviceType string, domain string, callback func(serviceType string, name string, host string, address string, port uint16, txt [][]byte)) {
	if serviceType == "" || ctx.Err() != nil {
		return
	}
	if domain == "" {
		domain = mdnsServiceDomain
	}

	sb, err := server.ServiceBrowserNew(iface, protocol, serviceType, domain, 0)
	if err != nil {
		if ctx.Err() == nil {
			log.Err(err).Msgf("ServiceBrowserNew failed for %s", serviceType)
		}
		return
	}

	for {
		select {
		case <-ctx.Done():
			return
		case service, ok := <-sb.AddChannel:
			if !ok {
				return
			}
			resolved, err := resolveService(server, service.Interface, service.Protocol, service.Name, service.Type, service.Domain)
			if err == nil && ctx.Err() == nil {
				callback(resolved.Type, resolved.Name, resolved.Host, resolved.Address, resolved.Port, resolved.Txt)
			}
		case _, ok := <-sb.RemoveChannel:
			if !ok {
				return
			}
		}
	}
}

// resolveService resolves a browsed service to a usable device address: a LAN
// IPv4 address (private, CGNAT, or on a directly connected prefix). ProtoInet
// pins the lookup to IPv4, since global IPv6 addresses announced by the device
// cannot be connected to. A resolved address outside these ranges fails too;
// the resolved service is still returned so callers can log the service
// identity.
func resolveService(server *avahi.Server, iface, protocol int32, name, serviceType, domain string) (avahi.Service, error) {
	resolved, err := server.ResolveService(iface, protocol, name, serviceType, domain, avahi.ProtoInet, 0)
	if err == nil {
		ip, parseErr := netip.ParseAddr(resolved.Address)
		if parseErr != nil || !isLanAddr(ip) {
			return resolved, fmt.Errorf("resolved address %s is not a LAN address", resolved.Address)
		}
	}
	return resolved, err
}

func (dm *DeviceManager) ScanWirelessDevices(ctx context.Context, timeout time.Duration) ([]model.Device, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	if timeout > 10*time.Second {
		timeout = 10 * time.Second
	}

	// A one-shot scan owns its bus connection. Cancelling it must not
	// disconnect the shared discovery server or leave a pending resolver.
	scanCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	devices := make([]model.Device, 0)
	if scanCtx.Err() != nil {
		return devices, nil
	}

	conn, err := dbus.ConnectSystemBus(dbus.WithContext(scanCtx))
	if err != nil {
		if scanCtx.Err() != nil {
			return devices, nil
		}
		return nil, err
	}

	// Disconnect first: Avahi frees all resources owned by this bus client.
	// Closing the local server afterwards wakes its signal dispatcher without
	// waiting for a Free reply from an unresponsive daemon.
	var server *avahi.Server
	defer func() {
		_ = conn.Close()
		if server != nil {
			server.Close()
		}
	}()

	server, err = avahi.ServerNew(conn)
	if err != nil {
		if scanCtx.Err() != nil {
			return devices, nil
		}
		return nil, err
	}
	if scanCtx.Err() != nil {
		return devices, nil
	}

	sb, err := server.ServiceBrowserNew(avahi.InterfaceUnspec, avahi.ProtoUnspec, mdnsServiceRemotePairing, mdnsServiceDomain, 0)
	if err != nil {
		if scanCtx.Err() != nil {
			return devices, nil
		}
		return nil, fmt.Errorf("service browser new failed: %w", err)
	}

	deviceMap := make(map[string]bool)

	for {
		select {
		case <-scanCtx.Done():
			return devices, nil
		case <-conn.Context().Done():
			return devices, nil
		case service, ok := <-sb.AddChannel:
			if !ok {
				return devices, nil
			}
			resolved, err := resolveService(server, service.Interface, service.Protocol, service.Name, service.Type, service.Domain)
			if scanCtx.Err() != nil || conn.Context().Err() != nil {
				return devices, nil
			}
			if err != nil {
				continue
			}

			// Avoid adding duplicates.
			if deviceMap[resolved.Address] {
				continue
			}
			deviceMap[resolved.Address] = true

			name := dm.parseName(resolved.Host)
			device := model.Device{
				ID:          utils.Md5(resolved.Name),
				Name:        name,
				ServiceName: service.Name,
				MacAddr:     "",
				IP:          resolved.Address,
				Port:        resolved.Port,
				Status:      model.Paired,
			}
			device.ParseDeviceClass()
			devices = append(devices, device)
		case _, ok := <-sb.RemoveChannel:
			// Drain removals so the avahi signal dispatch goroutine never
			// blocks on an unread channel while this one-shot scan runs.
			if !ok {
				return devices, nil
			}
		}
	}
}

// logAvahiService logs discovery metadata without exposing remote pairing
// authentication tags. Pairing still uses the original TXT records.
func (dm *DeviceManager) logAvahiService(event string, service avahi.Service) {
	log.Printf("%s name=%s type=%s ip=%s port=%d txt=%v",
		event, service.Name, service.Type, service.Address, service.Port,
		dm.parseTextRecordForLog(service.Txt))
}

// parseTextRecordForLog returns a separate map so redaction never changes
// the authentication tag consumed by pairing.
func (dm *DeviceManager) parseTextRecordForLog(txt [][]byte) map[string]string {
	record := dm.parseTextRecord(txt)
	if _, found := record["authTag"]; found {
		record["authTag"] = "[REDACTED]"
	}
	return record
}

func (dm *DeviceManager) parseTextRecord(txt [][]byte) map[string]string {
	result := make(map[string]string)
	for _, item := range txt {
		kv := strings.SplitN(string(item), "=", 2)
		if len(kv) == 2 {
			result[kv[0]] = kv[1]
		}
	}
	return result
}

func (dm *DeviceManager) parseTextRecordName(txt [][]byte) string {
	result := dm.parseTextRecord(txt)
	if name, ok := result["name"]; ok {
		return name
	}
	return ""
}

func (dm *DeviceManager) parseTextRecordIndentifier(txt [][]byte) string {
	result := dm.parseTextRecord(txt)
	if id, ok := result["identifier"]; ok {
		return id
	}
	return ""
}

func (dm *DeviceManager) parseTextRecordAuthTag(txt [][]byte) string {
	result := dm.parseTextRecord(txt)
	if id, ok := result["authTag"]; ok {
		return id
	}
	return ""
}

func (dm *DeviceManager) resetDiscoveryPairingThrottle() {
	dm.pairingMu.Lock()
	defer dm.pairingMu.Unlock()
	clear(dm.pairingCheckedAt)
}
