package clientapp

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"icontext/internal/applog"
	"icontext/internal/config"
	"icontext/internal/pathsel"
	"icontext/internal/pki"
	"icontext/internal/relay"
	"icontext/internal/tunnel"
)

func TestMetadataSettingsKeepRuntime(t *testing.T) {
	app, err := Open(t.TempDir(), Options{Protector: folderProtector{}})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Stop)
	original := app.run
	next := app.Settings()
	next.LastFolder, next.Theme, next.Autostart = filepath.Join(app.dataDir, "project"), config.ThemeDark, true
	if err := app.UpdateSettings(next); err != nil {
		t.Fatal(err)
	}
	if app.run != original || original.ctx.Err() != nil {
		t.Fatal("metadata settings restarted runtime")
	}
}

type settingsManager struct {
	closed, updates int
	last            pathsel.Candidates
}

func (*settingsManager) Current() (*tunnel.Session, error) { return nil, pathsel.ErrOffline }
func (*settingsManager) Status() pathsel.Status {
	return pathsel.Status{Path: pathsel.PathLAN, Address: "127.0.0.1:27200"}
}
func (manager *settingsManager) UpdateCandidates(next pathsel.Candidates) {
	manager.updates++
	manager.last = next
}
func (manager *settingsManager) Close() error { manager.closed++; return nil }

type settingsRelay struct{ stopped, updates int }

func (*settingsRelay) Start(context.Context) error                { return nil }
func (relay *settingsRelay) Stop()                                { relay.stopped++ }
func (*settingsRelay) Status() relay.Status                       { return relay.Status{} }
func (relay *settingsRelay) UpdateConfig(config.Relay, int) error { relay.updates++; return nil }

type settingsListener struct {
	done   chan struct{}
	once   sync.Once
	closed bool
}

func (listener *settingsListener) Accept() (net.Conn, error) {
	<-listener.done
	return nil, net.ErrClosed
}
func (listener *settingsListener) Close() error {
	listener.once.Do(func() { listener.closed = true; close(listener.done) })
	return nil
}
func (*settingsListener) Addr() net.Addr { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1} }

func settingsFixture(t *testing.T) (*App, *settingsManager, *settingsRelay, map[string]int) {
	t.Helper()
	ca, err := pki.NewCA()
	if err != nil {
		t.Fatal(err)
	}
	identity, err := pki.NewClient(ca, "fake-settings-client")
	if err != nil {
		t.Fatal(err)
	}
	caPEM, _, err := ca.PEM()
	if err != nil {
		t.Fatal(err)
	}
	certPEM, keyPEM, err := identity.PEM()
	if err != nil {
		t.Fatal(err)
	}
	settings := config.DefaultClient()
	settings.ServerID, settings.CACertPEM, settings.ClientCertPEM, settings.ClientKeyPEM = pki.ServerID(ca.Certificate), string(caPEM), string(certPEM), string(keyPEM)
	ctx, cancel := context.WithCancel(t.Context())
	manager, relay := &settingsManager{}, &settingsRelay{}
	events := applog.NewRecorder(nil)
	run := &runtime{ctx: ctx, cancel: cancel, manager: manager, relay: relay, listeners: make(map[string]ListenerStatus), forwarders: make(map[string]*localForwarder), events: events, changes: make(chan struct{}, 1)}
	counts := make(map[string]int)
	app := &App{dataDir: t.TempDir(), settings: settings, run: run, parent: t.Context(), events: events, options: Options{
		Protector: folderProtector{},
		Listen: func(_, address string) (net.Listener, error) {
			counts[address]++
			return &settingsListener{done: make(chan struct{})}, nil
		},
		Discover: func(context.Context, string, int) []netip.AddrPort { return nil },
	}}
	if err := app.startForwarders(run, settings); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Stop)
	return app, manager, relay, counts
}

func TestMetadataSavesDoNotRestartSessionOrListeners(t *testing.T) {
	app, manager, relay, counts := settingsFixture(t)
	run := app.run
	milvus, embed := run.forwarders["milvus"], run.forwarders["embed"]
	next := app.Settings()
	next.LastFolder, next.Theme, next.Autostart = filepath.Join(app.dataDir, "project"), config.ThemeLight, true
	if err := app.UpdateSettings(next); err != nil {
		t.Fatal(err)
	}
	if err := config.NewClientThemeStore(app.dataDir).SetTheme(config.ThemeDark); err != nil {
		t.Fatal(err)
	}
	if err := app.RememberFolder(filepath.Join(app.dataDir, "another")); err != nil {
		t.Fatal(err)
	}
	completion := &config.IndexCompletion{Path: next.LastFolder, Files: 3, Chunks: 64, FinishedAt: time.Now()}
	if err := app.UpdateIndexState(next.LastFolder, nil, true); err != nil {
		t.Fatal(err)
	}
	if err := app.UpdateIndexState(next.LastFolder, completion, false); err != nil {
		t.Fatal(err)
	}
	if app.run != run || manager.closed != 0 || manager.updates != 0 || relay.stopped != 0 || relay.updates != 0 || run.forwarders["milvus"] != milvus || run.forwarders["embed"] != embed {
		t.Fatal("metadata save disturbed session, relay, or listeners")
	}
	for address, count := range counts {
		if count != 1 {
			t.Fatalf("listener %s restarted %d times", address, count-1)
		}
	}
	stored, err := config.LoadClient(app.dataDir, folderProtector{})
	if err != nil || stored.Theme != config.ThemeDark || len(stored.CompletedIndexes) != 1 || len(stored.IncompleteIndexes) != 0 {
		t.Fatalf("metadata was not persisted: %v, %v", stored.CompletedIndexes, err)
	}
}

func TestListenerChangeOnlyRestartsAffectedListener(t *testing.T) {
	app, manager, relay, counts := settingsFixture(t)
	run := app.run
	milvus, embed := run.forwarders["milvus"], run.forwarders["embed"]
	next := app.Settings()
	next.Listeners["embed"] = config.Listener{Port: 18081, Enabled: true}
	if err := app.UpdateSettings(next); err != nil {
		t.Fatal(err)
	}
	if app.run != run || manager.closed != 0 || manager.updates != 0 || relay.stopped != 0 || run.forwarders["milvus"] != milvus || run.forwarders["embed"] == embed {
		t.Fatal("port save restarted unrelated runtime pieces")
	}
	if !embed.listener.(*settingsListener).closed || milvus.listener.(*settingsListener).closed || counts["127.0.0.1:19530"] != 1 || counts["127.0.0.1:8081"] != 1 || counts["127.0.0.1:18081"] != 1 {
		t.Fatal("wrong listeners restarted")
	}
}

func TestPathSettingsReevaluateWithoutRestartingListeners(t *testing.T) {
	app, manager, relay, _ := settingsFixture(t)
	run := app.run
	embed := run.forwarders["embed"]
	next := app.Settings()
	next.ManualLANAddresses = []string{"127.0.0.1:37200"}
	if err := app.UpdateSettings(next); err != nil {
		t.Fatal(err)
	}
	next = app.Settings()
	next.Relay = config.Relay{Enabled: true, Addr: "127.0.0.1", Port: 37000, Token: "fake-token", SecretKey: "fake-secret"}
	if err := app.UpdateSettings(next); err != nil {
		t.Fatal(err)
	}
	if app.run != run || manager.closed != 0 || manager.updates != 2 || relay.stopped != 0 || relay.updates != 1 || run.forwarders["embed"] != embed || manager.last.ManualLANAddresses[0] != "127.0.0.1:37200" {
		t.Fatal("path save restarted runtime or did not re-evaluate")
	}
}

func TestFailedListenerChangePreservesOtherListeners(t *testing.T) {
	app, manager, _, _ := settingsFixture(t)
	run := app.run
	milvus := run.forwarders["milvus"]
	listen := app.options.Listen
	app.options.Listen = func(network, address string) (net.Listener, error) {
		if address == "127.0.0.1:18081" {
			return nil, errors.New("fake occupied port")
		}
		return listen(network, address)
	}
	next := app.Settings()
	next.Listeners["embed"] = config.Listener{Port: 18081, Enabled: true}
	if err := app.UpdateSettings(next); err == nil {
		t.Fatal("occupied port accepted")
	}
	if app.run != run || manager.closed != 0 || run.forwarders["milvus"] != milvus || milvus.listener.(*settingsListener).closed || app.Settings().Listeners["embed"].Port != 8081 {
		t.Fatal("listener rollback disturbed unrelated state")
	}
}

func TestIndexHistoryPersistsAndDoesNotLeakMutableSlices(t *testing.T) {
	app, _, _, _ := settingsFixture(t)
	path := filepath.Join(app.dataDir, "project")
	if err := app.UpdateIndexState(path, nil, true); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.LoadClient(app.dataDir, folderProtector{})
	if err != nil || len(loaded.IncompleteIndexes) != 1 || loaded.IncompleteIndexes[0] != path {
		t.Fatal("incomplete mark not persisted")
	}
	copy := app.Settings()
	copy.IncompleteIndexes[0] = "mutated"
	if app.Settings().IncompleteIndexes[0] != path {
		t.Fatal("settings leaked incomplete list")
	}
	completion := &config.IndexCompletion{Files: 4, Chunks: 64, FinishedAt: time.Now()}
	if err := app.UpdateIndexState(path, completion, false); err != nil {
		t.Fatal(err)
	}
	loaded, err = config.LoadClient(app.dataDir, folderProtector{})
	if err != nil || len(loaded.IncompleteIndexes) != 0 || len(loaded.CompletedIndexes) != 1 || loaded.CompletedIndexes[0].Path != path || loaded.CompletedIndexes[0].Chunks != 64 {
		t.Fatal("completion not persisted")
	}
	copy = app.Settings()
	copy.CompletedIndexes[0].Path = "mutated"
	if app.Settings().CompletedIndexes[0].Path != path {
		t.Fatal("settings leaked completed list")
	}
}
