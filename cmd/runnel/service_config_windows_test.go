package main

import (
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// openService opens the service of the test in the Service Control Manager.
func (s *serviceTest) openService() (*mgr.Mgr, *mgr.Service) {
	s.t.Helper()
	m, err := mgr.Connect()
	if err != nil {
		s.t.Fatalf("connect to the service manager: %v", err)
	}
	srv, err := m.OpenService(s.name)
	if err != nil {
		_ = m.Disconnect()
		s.t.Fatalf("open service: %v", err)
	}
	return m, srv
}

// checkConfig (W48): what services.msc shows – the start type given to install (the
// test installs with --start manual, so that a service left behind does not start with
// Windows), the account and the recovery: restart after 10 s, 1 and 5 minutes, counted
// again after a day, also when the server ends with an error.
func (s *serviceTest) checkConfig(account string) {
	s.t.Helper()
	m, srv := s.openService()
	defer func() { _ = srv.Close(); _ = m.Disconnect() }()
	cfg, err := srv.Config()
	if err != nil {
		s.t.Fatal(err)
	}
	if cfg.StartType != mgr.StartManual || cfg.DelayedAutoStart || !strings.EqualFold(cfg.ServiceStartName, account) {
		s.t.Errorf("start type %d, delayed %v, account %q; want manual, %s", cfg.StartType, cfg.DelayedAutoStart, cfg.ServiceStartName, account)
	}
	actions, err := srv.RecoveryActions()
	if err != nil {
		s.t.Fatal(err)
	}
	want := []mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 10 * time.Second},
		{Type: mgr.ServiceRestart, Delay: time.Minute},
		{Type: mgr.ServiceRestart, Delay: 5 * time.Minute},
	}
	if !slices.Equal(actions, want) {
		s.t.Errorf("recovery actions %+v, want %+v", actions, want)
	}
	if reset, err := srv.ResetPeriod(); err != nil || reset != 24*60*60 {
		s.t.Errorf("reset period %d s, %v; want one day", reset, err)
	}
	if on, err := srv.RecoveryActionsOnNonCrashFailures(); err != nil || !on {
		s.t.Errorf("recovery on failures without crash: %v, %v", on, err)
	}
}

// crashAndRecover (W48): when the process of the service is killed, Windows starts it
// again after 10 seconds (first recovery action), with a new process.
func (s *serviceTest) crashAndRecover() {
	s.t.Helper()
	m, srv := s.openService()
	defer func() { _ = srv.Close(); _ = m.Disconnect() }()
	st, err := srv.Query()
	if err != nil || st.State != svc.Running || st.ProcessId == 0 {
		s.t.Fatalf("before the crash: %+v, %v", st, err)
	}
	old := st.ProcessId
	p, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, old)
	if err != nil {
		s.t.Fatalf("open the process of the service: %v", err)
	}
	err = windows.TerminateProcess(p, 1)
	_ = windows.CloseHandle(p)
	if err != nil {
		s.t.Fatalf("kill the service: %v", err)
	}
	deadline := time.Now().Add(60 * time.Second)
	for {
		st, err = srv.Query()
		if err == nil && st.State == svc.Running && st.ProcessId != 0 && st.ProcessId != old {
			break
		}
		if time.Now().After(deadline) {
			s.t.Fatalf("not restarted within 60 s after the crash: %+v, %v", st, err)
		}
		time.Sleep(500 * time.Millisecond)
	}
	s.waitHealth(func(h health) bool { return h.Status == "ok" })
}
