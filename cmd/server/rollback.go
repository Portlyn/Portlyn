package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"time"

	"github.com/joho/godotenv"

	"portlyn/internal/selfupdate"
	"portlyn/internal/store"
)

type installed struct {
	path       string
	oldProgram string
	mode       os.FileMode
	tag        string
	replacedAt time.Time
}

// restartOrPutBack starts the new version and returns to the old one when it
// does not work.
func restartOrPutBack(ctx context.Context, unit string, update installed) error {
	service := selfupdate.Service{Unit: unit}
	settings := unitSettings(ctx, service)
	if addr := settings["HTTP_ADDR"]; addr != "" {
		service.Healthy = func(ctx context.Context) error { return livez(ctx, addr) }
	}
	err := service.Restart(ctx)
	if err == nil {
		fmt.Println("Updated successfully.")
		return nil
	}
	if !errors.Is(err, selfupdate.ErrDidNotStart) {
		fmt.Fprintln(os.Stderr, "warning:", err)
		fmt.Println("Restart it manually with: sudo systemctl restart " + unit)
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Minute)
	defer cancel()
	if log := service.LastLog(ctx); log != "" {
		fmt.Fprintf(os.Stderr, "\n%s\n\n", log)
	}
	fmt.Fprintf(os.Stderr, "%s did not start. Going back to %s ...\n", update.tag, version)
	if err := service.Stop(ctx); err != nil {
		return err
	}
	if err := selfupdate.PutBack(update.path, update.oldProgram, update.mode); err != nil {
		return fmt.Errorf("put the old version back: %w", err)
	}
	if path := settings["DATABASE_PATH"]; path != "" && settings["DATABASE_URL"] == "" {
		if err := store.PutBackSnapshot(path, update.replacedAt); err != nil {
			return fmt.Errorf("put the database back: %w", err)
		}
	}
	if err := service.Restart(ctx); err != nil {
		return fmt.Errorf("%s was put back, but does not start either: %w", version, err)
	}
	return fmt.Errorf("%s did not start, %s is running again", update.tag, version)
}

func unitSettings(ctx context.Context, service selfupdate.Service) map[string]string {
	settings := map[string]string{}
	for _, file := range slices.Backward(service.EnvironmentFiles(ctx)) {
		values, err := godotenv.Read(file)
		if err != nil {
			continue
		}
		for name, value := range values {
			settings[name] = value
		}
	}
	return settings
}

func livez(ctx context.Context, addr string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, ownAPIURL(addr)+"/livez", nil)
	if err != nil {
		return err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("answered with %d", response.StatusCode)
	}
	return nil
}
