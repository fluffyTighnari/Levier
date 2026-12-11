//go:build windows

// Levier — Windows service management and service host.
//
// Copyright 2026 The Levier Authors.
package runner

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const serviceStopTimeout = 15 * time.Second

func installService(opts ServiceOptions) (ServiceStatus, error) {
	opts, err := normalizeServiceOptions(opts, true)
	if err != nil {
		return ServiceStatus{}, err
	}
	if opts.UserMode {
		return ServiceStatus{}, fmt.Errorf("runner: --user is not supported on Windows; configure the service account with sc.exe config")
	}
	binary, err := serviceBinaryPath(opts)
	if err != nil {
		return ServiceStatus{}, err
	}
	if opts.LogFile == "" {
		opts.LogFile = filepath.Join(filepath.Dir(opts.ConfigPath), "runner.log")
	}
	manager, err := mgr.Connect()
	if err != nil {
		return ServiceStatus{}, fmt.Errorf("runner: connect to service manager (run as administrator): %w", err)
	}
	defer manager.Disconnect()

	if existing, err := manager.OpenService(opts.Name); err == nil {
		_ = existing.Close()
		return ServiceStatus{}, fmt.Errorf("runner: service %q is already installed; run `levier runner service uninstall --name %s` first", opts.Name, opts.Name)
	}

	args := []string{
		"runner",
		"--config", opts.ConfigPath,
		"--service-name", opts.Name,
	}
	if opts.LogFile != "" {
		args = append(args, "--log-file", opts.LogFile)
	}
	service, err := manager.CreateService(opts.Name, binary, mgr.Config{
		DisplayName:      "Levier Host Runner",
		Description:      "Runs approved Levier App and Runtime specs from runner.yaml.",
		StartType:        mgr.StartAutomatic,
		ErrorControl:     mgr.ErrorNormal,
		DelayedAutoStart: true,
	}, args...)
	if err != nil {
		return ServiceStatus{}, fmt.Errorf("runner: create service: %w", err)
	}
	defer service.Close()
	_ = service.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 15 * time.Second},
	}, 86400)
	if err := service.Start(); err != nil {
		return ServiceStatus{}, fmt.Errorf("runner: service installed but failed to start: %w", err)
	}
	status, _ := queryService(opts)
	status.Detail = fmt.Sprintf("service %s; logs: %s", opts.Name, opts.LogFile)
	return status, nil
}

func uninstallService(opts ServiceOptions) (ServiceStatus, error) {
	opts, err := normalizeServiceOptions(opts, false)
	if err != nil {
		return ServiceStatus{}, err
	}
	manager, err := mgr.Connect()
	if err != nil {
		return ServiceStatus{}, fmt.Errorf("runner: connect to service manager (run as administrator): %w", err)
	}
	defer manager.Disconnect()
	service, err := manager.OpenService(opts.Name)
	if err != nil {
		if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
			return ServiceStatus{Name: opts.Name, State: ServiceNotInstalled}, nil
		}
		return ServiceStatus{}, fmt.Errorf("runner: open service: %w", err)
	}
	defer service.Close()

	if status, err := service.Query(); err == nil && status.State != svc.Stopped {
		_, _ = service.Control(svc.Stop)
		deadline := time.Now().Add(serviceStopTimeout)
		for time.Now().Before(deadline) {
			status, err = service.Query()
			if err == nil && status.State == svc.Stopped {
				break
			}
			time.Sleep(250 * time.Millisecond)
		}
	}
	if err := service.Delete(); err != nil {
		return ServiceStatus{}, fmt.Errorf("runner: delete service: %w", err)
	}
	return ServiceStatus{Name: opts.Name, State: ServiceNotInstalled}, nil
}

func queryService(opts ServiceOptions) (ServiceStatus, error) {
	opts, err := normalizeServiceOptions(opts, false)
	if err != nil {
		return ServiceStatus{}, err
	}
	manager, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return ServiceStatus{}, fmt.Errorf("runner: open service manager: %w", err)
	}
	defer windows.CloseServiceHandle(manager)
	name, err := windows.UTF16PtrFromString(opts.Name)
	if err != nil {
		return ServiceStatus{}, err
	}
	handle, err := windows.OpenService(manager, name, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
			return ServiceStatus{Name: opts.Name, State: ServiceNotInstalled}, nil
		}
		return ServiceStatus{}, fmt.Errorf("runner: open service: %w", err)
	}
	defer windows.CloseServiceHandle(handle)

	var status windows.SERVICE_STATUS_PROCESS
	var needed uint32
	if err := windows.QueryServiceStatusEx(handle, windows.SC_STATUS_PROCESS_INFO,
		(*byte)(unsafe.Pointer(&status)), uint32(unsafe.Sizeof(status)), &needed); err != nil {
		return ServiceStatus{}, fmt.Errorf("runner: query service: %w", err)
	}
	state := ServiceUnknown
	switch status.CurrentState {
	case windows.SERVICE_RUNNING, windows.SERVICE_START_PENDING, windows.SERVICE_CONTINUE_PENDING:
		state = ServiceRunning
	case windows.SERVICE_STOPPED, windows.SERVICE_STOP_PENDING, windows.SERVICE_PAUSED, windows.SERVICE_PAUSE_PENDING:
		state = ServiceStopped
	}
	return ServiceStatus{
		Name:   opts.Name,
		State:  state,
		Detail: fmt.Sprintf("pid=%d win32_exit=%d", status.ProcessId, status.Win32ExitCode),
	}, nil
}

func runAsService(name string, run func(context.Context) error) (bool, error) {
	isService, err := svc.IsWindowsService()
	if err != nil || !isService {
		return false, err
	}
	if strings.TrimSpace(name) == "" {
		name = DefaultServiceName
	}
	return true, svc.Run(name, &serviceHandler{run: run})
}

type serviceHandler struct {
	run func(context.Context) error
}

func (h *serviceHandler) Execute(_ []string, requests <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- h.run(ctx)
	}()
	current := svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	changes <- current
	for {
		select {
		case err := <-done:
			changes <- svc.Status{State: svc.Stopped}
			if err != nil {
				return false, 1
			}
			return false, 0
		case request := <-requests:
			switch request.Cmd {
			case svc.Interrogate:
				changes <- current
			case svc.Stop, svc.Shutdown:
				current = svc.Status{State: svc.StopPending}
				changes <- current
				cancel()
				select {
				case <-done:
				case <-time.After(serviceStopTimeout):
				}
				changes <- svc.Status{State: svc.Stopped}
				return false, 0
			}
		}
	}
}
