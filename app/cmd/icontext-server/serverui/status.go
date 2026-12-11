package serverui

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"icontext/internal/appinfo"
	"icontext/internal/config"
	"icontext/internal/gui"
	"icontext/internal/serverapp"
)

func (service *Service) Status() StatusView {
	settings, status := service.core.Settings(), service.core.Status()
	service.rememberSecrets(settings)
	service.mu.Lock()
	startupError := service.startupError
	service.mu.Unlock()
	if status.LastError == "" {
		status.LastError = startupError
	}
	view := StatusView{
		State: string(overallState(status)), ServerID: status.ServerID, ShortID: status.ServerID, Version: service.version, BuildID: appinfo.BuildID,
		Services: service.services(settings, status), Clients: clientViews(service.core.Clients(), status.Running, appinfo.BuildID),
		Error: service.redact(status.LastError),
	}
	if len(view.ShortID) > 8 {
		view.ShortID = view.ShortID[:8]
	}
	return view
}

func overallState(status serverapp.Status) gui.State {
	if !status.Running {
		return gui.Offline
	}
	if !status.Health.Milvus.Healthy || !status.Health.TEI.Healthy || !status.Relay.Running || !status.Relay.LoggedIn {
		return gui.Degraded
	}
	if status.LANEnabled && (!status.LANListening || !status.Discovering) {
		return gui.Degraded
	}
	return gui.OK
}

func (service *Service) services(settings config.Server, status serverapp.Status) []ServiceView {
	milvus := healthService("milvus", settings.Targets["milvus"], status.Health.Milvus, status.Running)
	embedding := healthService("embedding", settings.Targets["embed"], status.Health.TEI, status.Running)
	relay := ServiceView{ID: "relay", Address: relayAddress(settings), State: "offline", Detail: "relay_waiting", LastError: status.Relay.LastError}
	if !settings.Relay.Enabled {
		relay.State, relay.Detail = "disabled", "disabled"
	} else if status.Relay.Running && status.Relay.LoggedIn {
		relay.State, relay.Detail = "ok", "relay_ready"
	}
	lan := ServiceView{ID: "lan", Address: status.GatewayAddress, State: "offline", Detail: "lan_waiting", LastError: status.LastError}
	if !settings.LANEnabled {
		lan.State, lan.Detail, lan.Address = "disabled", "disabled", ""
	} else if status.Running && status.LANListening && status.Discovering {
		lan.State, lan.Detail = "ok", "lan_ready"
	}
	rows := []ServiceView{milvus, embedding, relay, lan}
	for index := range rows {
		rows[index].LastError = service.redact(rows[index].LastError)
	}
	return rows
}

func healthService(id, address string, health serverapp.HealthCheck, running bool) ServiceView {
	row := ServiceView{ID: id, Address: address, State: "offline", Detail: "health_waiting", LastError: health.LastError}
	if !running {
		row.Detail = "gateway_stopped"
	} else if health.Healthy {
		row.State, row.Detail = "ok", "health_ready"
	} else if health.TCP {
		row.State, row.Detail = "degraded", "health_tcp"
	} else if health.LastError != "" {
		row.Detail = "health_failed"
	}
	return row
}

func clientViews(clients []serverapp.Client, running bool, serverBuild string) []ClientView {
	views := make([]ClientView, 0, len(clients))
	for _, client := range clients {
		connection := client.Connection
		view := ClientView{
			Name: client.Name, Fingerprint: client.Fingerprint, Enabled: client.Enabled,
			Connected: running && client.Enabled && connection.Connected, RemoteAddr: connection.RemoteAddr,
			BuildID: client.BuildID, BuildState: clientBuildState(client.BuildID, serverBuild),
			Streams: connection.OpenStreams, BytesUp: connection.BytesIn, BytesDown: connection.BytesOut,
		}
		if view.Connected {
			view.Path = connection.Path
			if connection.RTTMeasured {
				millis := float64(connection.RTT) / float64(time.Millisecond)
				view.RTTMillis = &millis
			}
		} else {
			view.Streams = 0
		}
		seen := client.LastSeen
		if connection.LastSeen.After(seen) {
			seen = connection.LastSeen
		}
		if !seen.IsZero() {
			view.LastSeen = &seen
		}
		views = append(views, view)
	}
	slices.SortFunc(views, func(left, right ClientView) int {
		return cmp.Compare(strings.ToLower(left.Name), strings.ToLower(right.Name))
	})
	return views
}

func clientBuildState(clientBuild, serverBuild string) string {
	if !appinfo.IsValidBuildID(clientBuild) || !appinfo.IsValidBuildID(serverBuild) {
		return "unknown"
	}
	if appinfo.Newer(serverBuild, clientBuild) {
		return "available"
	}
	return "latest"
}
