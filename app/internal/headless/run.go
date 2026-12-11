package headless

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"log"
	"net"
	"os"
	"strconv"
	"time"

	"icontext/internal/atomicfile"
	"icontext/internal/clientapp"
	"icontext/internal/serverapp"
)

func RunServer(ctx context.Context, args []string, output io.Writer, coreOptions serverapp.Options) error {
	options, err := parseServer(args, output)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	app, err := serverapp.Open(options.dataDir, coreOptions)
	if err != nil {
		return err
	}
	settings := app.Settings()
	if options.relayAddress != "" {
		host, port, _ := net.SplitHostPort(options.relayAddress)
		settings.Relay.Addr = host
		settings.Relay.Port, _ = strconv.Atoi(port)
		settings.Relay.Enabled = true
	}
	if options.milvusUser != "" {
		settings.Milvus.User = options.milvusUser
	}
	applySecrets(&settings.Relay, &settings.Milvus)
	if err := app.UpdateSettings(settings); err != nil {
		return err
	}
	if options.addClient != "" {
		return exportClient(app, options, output)
	}
	ctx, cancel := options.context(ctx)
	defer cancel()
	if err := app.Start(ctx); err != nil {
		return err
	}
	defer app.Stop()
	if err := writeDashboard(app, options.dashboardRange, output); err != nil {
		return err
	}
	return monitor(ctx, "IContext Server", func() any { return app.Status() }, output)
}

func exportClient(app *serverapp.App, options serverOptions, output io.Writer) error {
	data, err := app.AddClient(options.addClient)
	if err != nil {
		return err
	}
	if err := atomicfile.Write(options.out, data); err != nil {
		for _, client := range app.Clients() {
			if client.Name == options.addClient {
				return errors.Join(err, app.RemoveClient(client.Fingerprint))
			}
		}
		return err
	}
	log.New(output, "IContext Server ", log.LstdFlags).Print("pairing file exported")
	return nil
}

func RunClient(ctx context.Context, args []string, output io.Writer, coreOptions clientapp.Options) error {
	options, err := parseClient(args, output)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	app, err := clientapp.Open(options.dataDir, coreOptions)
	if err != nil {
		return err
	}
	if options.importFile != "" {
		data, err := os.ReadFile(options.importFile)
		if err != nil {
			return err
		}
		if err := app.ImportPairing(data); err != nil {
			return err
		}
	}
	settings := app.Settings()
	applySecrets(&settings.Relay, &settings.Milvus)
	if err := app.UpdateSettings(settings); err != nil {
		return err
	}
	if options.importFile != "" {
		log.New(output, "IContext Client ", log.LstdFlags).Print("pairing file imported")
		return nil
	}
	ctx, cancel := options.context(ctx)
	defer cancel()
	if err := app.Start(ctx); err != nil {
		return err
	}
	defer app.Stop()
	return monitor(ctx, "IContext Client", func() any { return app.Status() }, output)
}

func monitor(ctx context.Context, appName string, status func() any, output io.Writer) error {
	logger := log.New(output, appName+" ", log.LstdFlags)
	logger.Print("headless started")
	var previous []byte
	logChange := func() error {
		data, err := json.Marshal(struct {
			App    string `json:"app"`
			Status any    `json:"status"`
		}{App: appName, Status: status()})
		if err != nil {
			return err
		}
		if !bytes.Equal(previous, data) {
			logger.Print(string(data))
			previous = data
		}
		return nil
	}
	if err := logChange(); err != nil {
		return err
	}
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			if err := logChange(); err != nil {
				return err
			}
			logger.Printf("headless stopped: %v", ctx.Err())
			return nil
		case <-ticker.C:
			if err := logChange(); err != nil {
				return err
			}
		}
	}
}
