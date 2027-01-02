// SPDX-License-Identifier: Apache-2.0

package manage

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net"
	"net/netip"
	"time"

	"github.com/sineferro/libhootl/files/secret"
	"github.com/sineferro/libhootl/net/httpserver"
	"github.com/sineferro/libhootl/net/tlscert"
	"github.com/sineferro/libhootl/net/tlsfiles"
	"github.com/sineferro/libhootl/redfish/service"
)

// certificate is what an address shows by TLS, and what a client has to trust of it, in PEM.
type certificate struct {
	config *tls.Config
	pem    string
}

// web is the Redfish face of a thing. Manager.tcp guards it.
type web struct {
	at     netip.AddrPort // as it was bound, and is bound again
	cert   certificate
	waits  net.Listener // bound, and not served yet
	stop   context.CancelFunc
	over   chan struct{}
	starts uint64 // of the controller that is served
	served net.Listener
	failed error // why serving ended, set before over is closed
	// failing says that it was logged that the thing is not served, and not yet that it is again.
	failing bool
}

// certificates makes what each address shows: the files of the Config, or one that is made for the address and holds for as
// long as the Manager.
func (m *Manager) certificates(files secret.Files) (func(netip.Addr) (certificate, error), error) {
	if c := m.config; c.Cert != "" {
		config, err := tlsfiles.Server(tlsfiles.Files{Cert: c.Cert, Key: c.Key, Insecure: files.TakeOpen}, m.clock,
			func(err error) { m.log.Warn("the last good certificate goes on", "error", err) })
		if err != nil {
			return nil, fmt.Errorf("cert: %w", err)
		}
		// The certificates alone, as the file may hold a key too.
		_, shown, err := tlscert.Read(c.Cert, m.clock.Now())
		if err != nil {
			return nil, fmt.Errorf("cert: %w", err)
		}
		var all []byte
		for _, one := range shown {
			all = append(all, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: one.Raw})...)
		}
		return func(netip.Addr) (certificate, error) { return certificate{config, string(all)}, nil }, nil
	}
	made := map[netip.Addr]certificate{}
	return func(at netip.Addr) (certificate, error) {
		if c, is := made[at]; is {
			return c, nil
		}
		now := m.clock.Now()
		cert, err := tlscert.SelfSigned(x509.Certificate{
			IPAddresses: []net.IP{at.AsSlice()}, NotBefore: now.Add(-24 * time.Hour), NotAfter: now.AddDate(1, 0, 0),
			KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		})
		if err != nil {
			return certificate{}, err
		}
		c := certificate{&tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12},
			string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]}))}
		made[at] = c
		return c, nil
	}, nil
}

// listen takes the address of the Redfish face of a thing.
func (m *Manager) listen(t *thing) error {
	l, err := net.Listen("tcp", t.web.at.String())
	if err != nil {
		return err
	}
	if at, is := l.Addr().(*net.TCPAddr); is {
		t.web.at = at.AddrPort()
	}
	t.web.waits = l
	return nil
}

// powered says whether the controller of a thing has power, and how often that has come back.
func (m *Manager) powered(shot *Shot, name string) (bool, uint64) {
	if p := shot.PDUs[name]; p != nil && p.Controller.Powered {
		return true, p.Controller.Starts
	}
	return false, 0
}

// tryAgain is how long a thing with power that is not served waits for the next try.
const tryAgain = time.Second

// reconcile has those things take connections whose controllers have power, and no other. A controller that has been without
// power since it was looked at starts anew, without its sessions. It says whether one with power is not served.
func (m *Manager) reconcile(ctx context.Context) (missing bool) {
	m.tcp.Lock()
	defer m.tcp.Unlock()
	if m.closed || ctx.Err() != nil {
		return false
	}
	shot := m.Now()
	for _, t := range m.things {
		if t.web == nil {
			continue
		}
		on, starts := m.powered(shot, t.Name)
		if err := t.web.ended(); err != nil {
			t.web.end()
			if !t.web.failing {
				m.log.Error("a PDU is no longer served by Redfish", "thing", t.Name, "error", err)
				t.web.failing = true
			}
			missing = missing || on
			continue // not at once, as it may end the same way
		}
		if t.web.stop != nil && (!on || starts != t.web.starts) {
			t.web.end()
		}
		if !on {
			t.web.drop()
			continue
		}
		if t.web.stop != nil {
			continue
		}
		if t.web.waits == nil {
			if err := m.listen(t); err != nil {
				if !t.web.failing {
					m.log.Error("a PDU is not served by Redfish", "thing", t.Name, "error", err)
					t.web.failing = true
				}
				missing = true
				continue
			}
		}
		if t.web.failing {
			m.log.Info("a PDU is served by Redfish again", "thing", t.Name)
			t.web.failing = false
		}
		m.serveWeb(ctx, t, starts)
	}
	return missing
}

// serveWeb serves the listener of a thing with a service of its own, so that no session of before holds.
func (m *Manager) serveWeb(ctx context.Context, t *thing, starts uint64) {
	w, l := t.web, t.web.waits
	ctx, w.stop = context.WithCancel(ctx)
	w.waits, w.served, w.failed, w.over, w.starts = nil, l, nil, make(chan struct{}), starts
	handler := service.Handler(service.Config{
		Tree:     func() service.Tree { return m.tree(t.Name) },
		Act:      func(_ context.Context, target string, body []byte) error { return m.act(t.Name, target, body) },
		Accounts: func() []service.Account { return m.config.Accounts },
		Clock:    m.clock,
		Log:      m.log,
	})
	go func(over chan struct{}) {
		defer close(over)
		if err := httpserver.Serve(ctx, l, httpserver.Config{Handler: handler, TLS: w.cert.config, Log: m.log}); err != nil {
			w.failed = err
			select {
			case m.again <- struct{}{}:
			default:
			}
		}
	}(w.over)
}

// ended is why the server of a listener has ended by itself, nil while it serves or where there is none.
func (w *web) ended() error {
	if w.stop == nil {
		return nil
	}
	select {
	case <-w.over:
		return w.failed
	default:
		return nil
	}
}

// end closes the listener of a server and its connections, and waits until it is gone.
func (w *web) end() {
	if w.stop != nil {
		w.stop()
		<-w.over
		w.stop = nil
	}
}

// drop closes a listener that is not served.
func (w *web) drop() {
	if w.waits != nil {
		_ = w.waits.Close()
		w.waits = nil
	}
}

// watch follows the plant's word of power, until ctx ends.
func (m *Manager) watch(ctx context.Context) {
	defer m.closeWeb()
	for {
		changed := m.plant.PowerChanged() // before the look, so that no change is missed
		var later <-chan time.Time        // nil, and never, while all are served
		if m.reconcile(ctx) {
			later = m.clock.NewTimer(tryAgain).C()
		}
		if m.settled != nil {
			select {
			case m.settled <- struct{}{}:
			case <-ctx.Done():
			}
		}
		select {
		case <-changed:
		case <-m.again:
		case <-later:
		case <-ctx.Done():
			return
		}
	}
}

func (m *Manager) closeWeb() {
	m.tcp.Lock()
	defer m.tcp.Unlock()
	m.closed = true
	for _, t := range m.things {
		if t.web != nil {
			t.web.end()
			t.web.drop()
		}
	}
}

// RedfishAddresses are those that the things answer Redfish at while they have power, by their names.
func (m *Manager) RedfishAddresses() map[string]netip.AddrPort {
	m.tcp.Lock()
	defer m.tcp.Unlock()
	all := map[string]netip.AddrPort{}
	for _, t := range m.things {
		if t.web != nil {
			all[t.Name] = t.web.at
		}
	}
	return all
}

// none is the tree of a PDU that the plant does not have.
type none struct{}

func (none) Resource(string) (any, bool, bool) { return nil, false, false }

func (m *Manager) tree(name string) service.Tree {
	if p := m.Now().PDUs[name]; p != nil {
		return p.redfish()
	}
	return none{}
}

// act does an action that a resource of a PDU offers, as the operator's own acts.
func (m *Manager) act(name, target string, body []byte) error {
	var a action
	var offered bool
	if p := m.Now().PDUs[name]; p != nil {
		a, offered = p.redfish().actions[target]
	}
	if !offered {
		return &service.Problem{ID: "ActionNotSupported", Args: []string{target}}
	}
	var sent map[string]any
	if err := json.Unmarshal(body, &sent); err != nil {
		return &service.Problem{ID: "MalformedJSON"}
	}
	value, err := a.chosen(sent)
	if err != nil {
		return err
	}
	_, err = m.plant.DoAll(a.do(value))
	return err
}
