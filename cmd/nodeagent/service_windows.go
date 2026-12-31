package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/eventlog"
	"golang.org/x/sys/windows/svc/mgr"
)

const (
	serviceName    = "portlyn-nodeagent"
	serviceAccount = `NT AUTHORITY\LocalService`
)

func runService(run func(context.Context, []string) error) error {
	managed, err := svc.IsWindowsService()
	if err != nil {
		return err
	}
	if !managed {
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer cancel()
		return run(ctx, os.Args[1:])
	}
	if events, err := eventlog.Open(serviceName); err == nil {
		defer events.Close()
		log.SetFlags(0)
		log.SetOutput(eventWriter{events})
	}
	return svc.Run(serviceName, service(run))
}

// eventWriter sends log lines to the event viewer of Windows.
type eventWriter struct{ events *eventlog.Log }

func (w eventWriter) Write(line []byte) (int, error) {
	return len(line), w.events.Info(1, strings.TrimSpace(string(line)))
}

type service func(context.Context, []string) error

func (run service) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- run(ctx, os.Args[1:]) }()
	status <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case err := <-done:
			if err != nil {
				log.Print(err)
				return true, 1
			}
			return false, 0
		case request := <-requests:
			switch request.Cmd {
			case svc.Interrogate:
				status <- request.CurrentStatus
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending}
				cancel()
			}
		}
	}
}

func runServiceCommand(args []string) error {
	if len(args) == 0 || (args[0] != "install" && args[0] != "uninstall") {
		return errors.New("usage: portlyn-nodeagent service install --api <url> --token <token> [--name <name>] | uninstall")
	}
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("run this in a PowerShell window that was started as administrator")
	}
	manager, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer manager.Disconnect()
	program := filepath.Join(os.Getenv("ProgramFiles"), "Portlyn", "portlyn-nodeagent.exe")
	data := filepath.Join(os.Getenv("ProgramData"), "Portlyn", "nodeagent")
	if args[0] == "uninstall" {
		return uninstallService(manager, program, data)
	}
	fs := flag.NewFlagSet("service install", flag.ContinueOnError)
	api := fs.String("api", "", "address of the hub")
	token := fs.String("token", "", "enrollment token")
	name := fs.String("name", "", "node name (default: name of this computer)")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *api == "" || *token == "" {
		return errors.New("--api and --token are required")
	}
	return installService(manager, program, data, *api, *token, *name)
}

// installService also replaces an older installation and starts it again.
func installService(manager *mgr.Mgr, program, data, api, token, name string) error {
	if err := stopService(manager); err != nil {
		return err
	}
	if err := copyProgram(program); err != nil {
		return err
	}
	if err := os.MkdirAll(data, 0o700); err != nil {
		return err
	}
	// LocalService, SYSTEM and administrators, nobody else.
	out, err := exec.Command("icacls", data, "/inheritance:r", "/grant:r", "*S-1-5-19:(OI)(CI)F", "*S-1-5-18:(OI)(CI)F", "*S-1-5-32-544:(OI)(CI)F").CombinedOutput()
	if err != nil {
		return fmt.Errorf("protect %s: %v: %s", data, err, out)
	}
	tokenFile := filepath.Join(data, "enrollment-token")
	if err := os.WriteFile(tokenFile, []byte(token), 0o600); err != nil {
		return err
	}
	args := []string{"--api", api, "--state", filepath.Join(data, "state.json"), "--token-file", tokenFile}
	if name != "" {
		args = append(args, "--name", name)
	}
	config := mgr.Config{
		DisplayName:      "Portlyn node agent",
		Description:      "Connects this computer to Portlyn.",
		StartType:        mgr.StartAutomatic,
		ServiceStartName: serviceAccount,
	}
	service, err := manager.OpenService(serviceName)
	if err == nil {
		if err := service.Delete(); err != nil {
			service.Close()
			return err
		}
		service.Close()
	}
	// Windows removes the old service once every handle to it is closed.
	for try := 0; ; try++ {
		service, err = manager.CreateService(serviceName, program, config, args...)
		if err == nil {
			break
		}
		if try == 10 || !errors.Is(err, windows.ERROR_SERVICE_MARKED_FOR_DELETE) {
			return fmt.Errorf("create the service: %w", err)
		}
		time.Sleep(time.Second)
	}
	defer service.Close()
	restart := []mgr.RecoveryAction{{Type: mgr.ServiceRestart, Delay: 5 * time.Second}}
	if err := service.SetRecoveryActions(restart, 86400); err != nil {
		return err
	}
	// Fails if the source exists, which is just as good.
	_ = eventlog.InstallAsEventCreate(serviceName, eventlog.Error|eventlog.Warning|eventlog.Info)
	if err := service.Start(); err != nil {
		return fmt.Errorf("start the service: %w", err)
	}
	fmt.Println("The node agent is running. Its log is in the event viewer under Windows Logs, Application.")
	return nil
}

func uninstallService(manager *mgr.Mgr, program, data string) error {
	if err := stopService(manager); err != nil {
		return err
	}
	if service, err := manager.OpenService(serviceName); err == nil {
		err = service.Delete()
		service.Close()
		if err != nil {
			return err
		}
	}
	_ = eventlog.Remove(serviceName)
	if err := os.RemoveAll(data); err != nil {
		return err
	}
	// A running program cannot delete itself, so Windows does it at the next start.
	if err := os.Remove(program); err != nil && !os.IsNotExist(err) {
		path, err := windows.UTF16PtrFromString(program)
		if err != nil {
			return err
		}
		if err := windows.MoveFileEx(path, nil, windows.MOVEFILE_DELAY_UNTIL_REBOOT); err != nil {
			return err
		}
	}
	fmt.Println("The Portlyn node agent is removed from this machine.")
	return nil
}

func stopService(manager *mgr.Mgr) error {
	service, err := manager.OpenService(serviceName)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return nil
	}
	if err != nil {
		return err
	}
	defer service.Close()
	status, err := service.Query()
	if err != nil {
		return err
	}
	if status.State != svc.Stopped {
		if _, err := service.Control(svc.Stop); err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
			return err
		}
	}
	for deadline := time.Now().Add(20 * time.Second); status.State != svc.Stopped; {
		if time.Now().After(deadline) {
			return errors.New("the running service did not stop")
		}
		time.Sleep(200 * time.Millisecond)
		if status, err = service.Query(); err != nil {
			return err
		}
	}
	return nil
}

func copyProgram(target string) error {
	current, err := os.Executable()
	if err != nil {
		return err
	}
	if strings.EqualFold(current, target) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	source, err := os.Open(current)
	if err != nil {
		return err
	}
	defer source.Close()
	copied, err := os.Create(target)
	if err != nil {
		return err
	}
	if _, err := io.Copy(copied, source); err != nil {
		copied.Close()
		return err
	}
	return copied.Close()
}
