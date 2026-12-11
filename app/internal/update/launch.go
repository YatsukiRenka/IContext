package update

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
)

func LaunchHelper(ctx context.Context, executable string, manifest Manifest, minimized bool, dataDir string, operations HelperOperations) error {
	if operations == nil {
		return errors.New("update: helper operations are required")
	}
	files := Files(executable)
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return err
	}
	options := HelperOptions{Executable: files.Executable, Staging: files.Staging, Backup: files.Backup,
		ReadyFile: files.Ready, HealthFile: files.Health, DataDir: dataDir, Token: hex.EncodeToString(bytes),
		BuildID: manifest.BuildID, Size: manifest.Size, SHA256: manifest.SHA256, ParentPID: os.Getpid(), Minimized: minimized}
	if err := validateHelperOptions(options); err != nil {
		return err
	}
	if err := VerifyFile(files.Staging, manifest); err != nil {
		return err
	}
	process, err := operations.Start(files.Staging, options.Arguments())
	if err != nil {
		return fmt.Errorf("update: start staged helper: %w", err)
	}
	if err := operations.WaitForHealth(ctx, files.Ready, options.Token, process, HelperReadyTimeout); err != nil {
		stopErr := process.Stop()
		return fmt.Errorf("update: helper did not confirm startup: %w", errors.Join(err, stopErr))
	}
	if !process.Alive() {
		return fmt.Errorf("update: helper exited after startup confirmation")
	}
	if err := WriteSignal(files.Ready, options.Token+":install"); err != nil {
		return errors.Join(err, process.Stop())
	}
	return nil
}
