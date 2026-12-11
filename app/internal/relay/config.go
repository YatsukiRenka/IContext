package relay

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/fatedier/frp/pkg/config/source"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/fatedier/frp/pkg/config/v1/validation"
	"github.com/fatedier/frp/pkg/policy/security"

	"icontext/internal/config"
)

const DefaultProxyName = "icontext-gateway"
const VisitorName = "icontext-gateway-visitor"

type settings struct {
	relay   config.Relay
	port    int
	visitor bool
}

func buildConfig(dataDir string, settings settings) (*v1.ClientCommonConfig, *source.Aggregator, error) {
	if err := validateSettings(settings); err != nil {
		return nil, nil, err
	}
	common := &v1.ClientCommonConfig{
		ServerAddr: settings.relay.Addr, ServerPort: settings.relay.Port,
		Auth:          v1.AuthClientConfig{Method: "token", Token: settings.relay.Token},
		LoginFailExit: new(false),
		Log:           v1.LogConfig{To: filepath.Join(dataDir, "logs", "frp.log"), Level: "info", MaxDays: 7, DisablePrintColor: true},
	}
	if err := common.Complete(); err != nil {
		return nil, nil, err
	}
	proxies, visitors := configurers(settings)
	unsafeFeatures := security.NewUnsafeFeatures(nil)
	if _, err := validation.ValidateAllClientConfig(common, proxies, visitors, unsafeFeatures); err != nil {
		return nil, nil, err
	}
	configSource := source.NewConfigSource()
	if err := configSource.ReplaceAll(proxies, visitors); err != nil {
		return nil, nil, err
	}
	return common, source.NewAggregator(configSource), nil
}

func validateSettings(settings settings) error {
	if strings.TrimSpace(settings.relay.Addr) == "" {
		return errors.New("relay: server address is required")
	}
	if settings.relay.Port < 1 || settings.relay.Port > 65535 || settings.port < 1 || settings.port > 65535 {
		return errors.New("relay: ports must be between 1 and 65535")
	}
	if settings.relay.Token == "" || settings.relay.SecretKey == "" {
		return errors.New("relay: token and STCP secret are required")
	}
	return nil
}

func proxyName(settings settings) string {
	if settings.relay.ProxyName != "" {
		return settings.relay.ProxyName
	}
	return DefaultProxyName
}

func configurers(settings settings) ([]v1.ProxyConfigurer, []v1.VisitorConfigurer) {
	if settings.visitor {
		visitor := &v1.STCPVisitorConfig{VisitorBaseConfig: v1.VisitorBaseConfig{
			Name: VisitorName, Type: "stcp", ServerName: proxyName(settings),
			SecretKey: settings.relay.SecretKey, BindAddr: "127.0.0.1", BindPort: settings.port,
		}}
		visitor.Complete()
		return nil, []v1.VisitorConfigurer{visitor}
	}
	proxy := &v1.STCPProxyConfig{
		ProxyBaseConfig: v1.ProxyBaseConfig{
			Name: proxyName(settings), Type: "stcp",
			ProxyBackend: v1.ProxyBackend{LocalIP: "127.0.0.1", LocalPort: settings.port},
		},
		Secretkey: settings.relay.SecretKey,
	}
	proxy.Complete()
	return []v1.ProxyConfigurer{proxy}, nil
}
