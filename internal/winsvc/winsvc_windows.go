//go:build windows

package winsvc

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/eventlog"
	"golang.org/x/sys/windows/svc/mgr"
)

// Event ids in the Event Viewer.
const (
	eventInfo  = 1
	eventWarn  = 2
	eventError = 3
)

// Recovery after a failure: restart after 10 seconds, then after 1 and 5 minutes; the
// count starts again after a day without failures.
var recovery = []mgr.RecoveryAction{
	{Type: mgr.ServiceRestart, Delay: 10 * time.Second},
	{Type: mgr.ServiceRestart, Delay: time.Minute},
	{Type: mgr.ServiceRestart, Delay: 5 * time.Minute},
}

const recoveryReset = 24 * 60 * 60 // seconds

// connect connects to the Service Control Manager.
func connect() (*mgr.Mgr, error) {
	m, err := mgr.Connect()
	if err != nil {
		return nil, explain(err, "")
	}
	return m, nil
}

// explain turns errors of the Service Control Manager into messages for users.
func explain(err error, name string) error {
	switch {
	case errors.Is(err, windows.ERROR_ACCESS_DENIED):
		return errors.New("access denied; run the command in a console started as administrator")
	case errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST):
		return NotInstalledError{Name: name}
	case errors.Is(err, windows.ERROR_SERVICE_EXISTS):
		return fmt.Errorf("service %q is already installed; remove it first with \"runnel service uninstall --name %s\" or choose another --name", name, name)
	case errors.Is(err, windows.ERROR_SERVICE_LOGON_FAILED):
		return fmt.Errorf("service %q cannot log on with its account: check the password, and that the account has the right \"Log on as a service\" (local security policy)", name)
	}
	return err
}

func open(m *mgr.Mgr, name string) (*mgr.Service, error) {
	s, err := m.OpenService(name)
	if err != nil {
		return nil, explain(err, name)
	}
	return s, nil
}

// Install registers the service, or – if it is installed already – changes it to c
// (S85; a running service keeps its old settings until it is restarted). It sets the
// recovery actions and the event source and prepares the folders of the service.
func Install(c Config) error {
	m, err := connect()
	if err != nil {
		return err
	}
	defer func() { _ = m.Disconnect() }()
	account := NormalizeAccount(c.Account)
	s, created, err := createOrUpdate(m, c, account)
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	undo := func(cause error) error {
		if created {
			_ = s.Delete()
		}
		return cause
	}
	if err := s.SetRecoveryActions(recovery, recoveryReset); err != nil {
		return undo(fmt.Errorf("cannot set the recovery actions: %w", err))
	}
	// Also restart when the server ends with an error (e.g. its port is taken), not
	// only when it crashes.
	if err := s.SetRecoveryActionsOnNonCrashFailures(true); err != nil {
		return undo(fmt.Errorf("cannot set the recovery actions: %w", err))
	}
	if err := eventlog.InstallAsEventCreate(c.Name, eventlog.Error|eventlog.Warning|eventlog.Info); err != nil &&
		!strings.Contains(err.Error(), "exists") {
		return undo(fmt.Errorf("cannot register the event source %q: %w", c.Name, err))
	}
	// The folders of the certificate and the history belong to all services together.
	accounts := append([]string{account}, otherAccounts(m, c.Name)...)
	if err := prepareLogDir(c.LogDir, account); err != nil {
		_ = eventlog.Remove(c.Name)
		return undo(err)
	}
	if c.TLSDir != "" {
		if err := prepareTLSDir(c.TLSDir, accounts...); err != nil {
			_ = eventlog.Remove(c.Name)
			return undo(err)
		}
	}
	if c.SecretsDir != "" {
		err := PrepareSecretsDir(c.SecretsDir)
		if err == nil && account != AccountLocalSystem {
			err = grant(c.SecretsDir, account, windows.GENERIC_READ|windows.GENERIC_EXECUTE)
		}
		if err != nil {
			_ = eventlog.Remove(c.Name)
			return undo(err)
		}
	}
	if c.HistoryDir != "" {
		var err error
		if c.HistoryShared {
			err = prepareLogDir(c.HistoryDir, account)
		} else {
			err = prepareTLSDir(c.HistoryDir, accounts...) // it holds outputs and errors of runs (ADR 0026)
		}
		if err != nil {
			_ = eventlog.Remove(c.Name)
			return undo(err)
		}
	}
	return nil
}

// otherAccounts returns the accounts of the installed Runnel services but name: a second
// service with another account must not lock the first out of the folders they share.
// Services that cannot be read are left out.
func otherAccounts(m *mgr.Mgr, name string) []string {
	names, err := m.ListServices()
	if err != nil {
		return nil
	}
	var accounts []string
	for _, n := range names {
		if strings.EqualFold(n, name) {
			continue
		}
		p, err := windows.UTF16PtrFromString(n)
		if err != nil {
			continue
		}
		h, err := windows.OpenService(m.Handle, p, windows.SERVICE_QUERY_CONFIG)
		if err != nil {
			continue
		}
		s := &mgr.Service{Name: n, Handle: h}
		cfg, err := s.Config()
		_ = s.Close()
		if err != nil || cfg.ServiceStartName == "" {
			continue // "" is LocalSystem, which always has access
		}
		if args, err := commandArgs(cfg.BinaryPathName); err != nil || !(Info{Args: args}).IsRunnel() {
			continue
		}
		account := NormalizeAccount(cfg.ServiceStartName)
		if _, _, _, err := windows.LookupSID("", account); account != AccountLocalSystem && err == nil {
			accounts = append(accounts, account)
		}
	}
	return accounts
}

// createOrUpdate creates the service, or changes the installed one of the same name if
// it is a Runnel service; created tells which.
func createOrUpdate(m *mgr.Mgr, c Config, account string) (*mgr.Service, bool, error) {
	if s, err := m.OpenService(c.Name); err == nil {
		if err := update(s, c, account); err != nil {
			_ = s.Close()
			return nil, false, err
		}
		return s, false, nil
	}
	cfg := mgr.Config{
		DisplayName:      c.DisplayName,
		Description:      c.Description,
		StartType:        startType(c.Start),
		DelayedAutoStart: c.Start == StartDelayed || c.Start == "",
		ServiceStartName: account,
		Password:         c.Password,
	}
	if account == AccountLocalSystem {
		cfg.ServiceStartName = "" // LocalSystem
	}
	s, err := m.CreateService(c.Name, c.Exe, cfg, c.Args...)
	if err != nil {
		return nil, false, explain(err, c.Name)
	}
	return s, true, nil
}

func startType(start string) uint32 {
	if start == StartManual {
		return mgr.StartManual
	}
	return mgr.StartAutomatic
}

// update changes an installed service to c. Only Runnel services are changed, so that
// a wrong --name cannot rewrite another program's service.
func update(s *mgr.Service, c Config, account string) error {
	cfg, err := s.Config()
	if err != nil {
		return explain(err, c.Name)
	}
	if args, err := commandArgs(cfg.BinaryPathName); err != nil || !(Info{Args: args}).IsRunnel() {
		return fmt.Errorf("service %q is installed but does not run runnel (%s); choose another --name", c.Name, cfg.BinaryPathName)
	}
	cfg.BinaryPathName = syscall.EscapeArg(c.Exe)
	for _, a := range c.Args {
		cfg.BinaryPathName += " " + syscall.EscapeArg(a)
	}
	cfg.DisplayName, cfg.Description = c.DisplayName, c.Description
	cfg.StartType, cfg.DelayedAutoStart = startType(c.Start), c.Start == StartDelayed || c.Start == ""
	builtin := !NeedsPassword(account) && !strings.HasSuffix(account, "$")
	before := cfg.ServiceStartName
	cfg.ServiceStartName, cfg.Password = account, c.Password // an empty password keeps the one set
	if err := s.UpdateConfig(cfg); err != nil {
		return explain(err, c.Name)
	}
	if builtin && !strings.EqualFold(NormalizeAccount(before), account) {
		// A built-in account has no password: clear the one of the previous account.
		empty, _ := syscall.UTF16PtrFromString("")
		if err := windows.ChangeServiceConfig(s.Handle, windows.SERVICE_NO_CHANGE, windows.SERVICE_NO_CHANGE, windows.SERVICE_NO_CHANGE,
			nil, nil, nil, nil, nil, empty, nil); err != nil {
			return explain(err, c.Name)
		}
	}
	return nil
}

// commandArgs returns the arguments of a command line, without the program.
func commandArgs(command string) ([]string, error) {
	parts, err := windows.DecomposeCommandLine(command)
	if err != nil || len(parts) == 0 {
		return nil, err
	}
	return parts[1:], nil
}

// prepareTLSDir creates the folder of the self-signed certificate and protects it: it
// holds the private key, so only the accounts, Administrators and SYSTEM may use it;
// inherited permissions (e.g. read for all users of %ProgramData%) are removed.
func prepareTLSDir(dir string, accounts ...string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("cannot create the folder %s: %w", dir, err)
	}
	trustees := []string{"S-1-5-32-544", "S-1-5-18"} // Administrators, SYSTEM
	var sids []*windows.SID
	for _, s := range trustees {
		sid, err := windows.StringToSid(s)
		if err != nil {
			return err
		}
		sids = append(sids, sid)
	}
	for _, account := range accounts {
		if account == AccountLocalSystem {
			continue
		}
		sid, _, _, err := windows.LookupSID("", account)
		if err != nil {
			return fmt.Errorf("account %q not found: %w", account, err)
		}
		if !slices.ContainsFunc(sids, sid.Equals) {
			sids = append(sids, sid)
		}
	}
	entries := make([]windows.EXPLICIT_ACCESS, len(sids))
	for i, sid := range sids {
		entries[i] = windows.EXPLICIT_ACCESS{
			AccessPermissions: windows.GENERIC_ALL,
			AccessMode:        windows.SET_ACCESS,
			Inheritance:       windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT,
			Trustee: windows.TRUSTEE{
				TrusteeForm:  windows.TRUSTEE_IS_SID,
				TrusteeType:  windows.TRUSTEE_IS_UNKNOWN,
				TrusteeValue: windows.TrusteeValueFromSID(sid),
			},
		}
	}
	acl, err := windows.ACLFromEntries(entries, nil)
	if err != nil {
		return fmt.Errorf("cannot set the permissions of %s: %w", dir, err)
	}
	info := windows.SECURITY_INFORMATION(windows.DACL_SECURITY_INFORMATION | windows.PROTECTED_DACL_SECURITY_INFORMATION)
	if err := windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, info, nil, nil, acl, nil); err != nil {
		return fmt.Errorf("cannot set the permissions of %s: %w", dir, err)
	}
	return nil
}

// prepareLogDir creates the log folder and lets the account write to it (modify).
func prepareLogDir(dir, account string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("cannot create the log folder %s: %w", dir, err)
	}
	if account == AccountLocalSystem {
		return nil
	}
	return grant(dir, account, windows.GENERIC_READ|windows.GENERIC_WRITE|windows.GENERIC_EXECUTE|windows.DELETE)
}

// grant adds access for the account to the permissions of dir, inherited by its content.
func grant(dir, account string, access windows.ACCESS_MASK) error {
	sid, _, _, err := windows.LookupSID("", account)
	if err != nil {
		return fmt.Errorf("account %q not found: %w", account, err)
	}
	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return fmt.Errorf("cannot read the permissions of %s: %w", dir, err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return fmt.Errorf("cannot read the permissions of %s: %w", dir, err)
	}
	acl, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{{
		AccessPermissions: access,
		AccessMode:        windows.GRANT_ACCESS,
		Inheritance:       windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT,
		Trustee: windows.TRUSTEE{
			TrusteeForm:  windows.TRUSTEE_IS_SID,
			TrusteeType:  windows.TRUSTEE_IS_USER,
			TrusteeValue: windows.TrusteeValueFromSID(sid),
		},
	}}, dacl)
	if err != nil {
		return fmt.Errorf("cannot set the permissions of %s: %w", dir, err)
	}
	if err := windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		return fmt.Errorf("cannot set the permissions of %s: %w", dir, err)
	}
	return nil
}

// Uninstall stops the service if it runs, removes it and its event source. The log
// files are kept.
func Uninstall(name string, progress func(string)) error {
	if err := Stop(name, StopWait, progress); err != nil && !errors.Is(err, errNotRunning) {
		return err
	}
	m, err := connect()
	if err != nil {
		return err
	}
	defer func() { _ = m.Disconnect() }()
	s, err := open(m, name)
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	if err := s.Delete(); err != nil {
		return explain(err, name)
	}
	_ = eventlog.Remove(name)
	return nil
}

// Start starts the service.
func Start(name string) error {
	m, err := connect()
	if err != nil {
		return err
	}
	defer func() { _ = m.Disconnect() }()
	s, err := open(m, name)
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	if err := s.Start(); err != nil {
		if errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
			return fmt.Errorf("service %q is already running", name)
		}
		return explain(err, name)
	}
	return nil
}

var errNotRunning = errors.New("not running")

// Stop stops the service and waits up to wait until it has stopped; progress gets a
// message while it waits.
func Stop(name string, wait time.Duration, progress func(string)) error {
	m, err := connect()
	if err != nil {
		return err
	}
	defer func() { _ = m.Disconnect() }()
	s, err := open(m, name)
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	st, err := s.Query()
	if err != nil {
		return explain(err, name)
	}
	if st.State == svc.Stopped {
		return fmt.Errorf("service %q is not running: %w", name, errNotRunning)
	}
	if st.State != svc.StopPending {
		if _, err := s.Control(svc.Stop); err != nil {
			return explain(err, name)
		}
	}
	progress(fmt.Sprintf("Stopping service %s (running runs get the time of --stop-timeout to end) ...", name))
	for deadline := time.Now().Add(wait); ; time.Sleep(300 * time.Millisecond) {
		st, err := s.Query()
		if err != nil {
			return explain(err, name)
		}
		if st.State == svc.Stopped {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("service %q has not stopped after %s; see the log file and the Event Viewer", name, wait)
		}
	}
}

// CheckRights reports an error if the program may not install or change services: that
// needs administrator rights.
func CheckRights() error {
	m, err := connect()
	if err != nil {
		return err
	}
	return m.Disconnect()
}

// openToRead opens the service only to read its state and settings. Unlike connect and
// open, which ask for all rights, this works without administrator rights.
func openToRead(name string) (*mgr.Service, error) {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return nil, explain(err, "")
	}
	defer func() { _ = windows.CloseServiceHandle(m) }()
	return openWith(m, name)
}

// openWith opens the service to read it, with an open service manager.
func openWith(m windows.Handle, name string) (*mgr.Service, error) {
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	h, err := windows.OpenService(m, n, windows.SERVICE_QUERY_CONFIG|windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return nil, explain(err, name)
	}
	return &mgr.Service{Name: name, Handle: h}, nil
}

// Status describes the service; it needs no administrator rights.
func Status(name string) (Info, error) {
	s, err := openToRead(name)
	if err != nil {
		return Info{}, err
	}
	defer func() { _ = s.Close() }()
	return describe(s)
}

// List describes the services that run Runnel, by name; it needs no administrator
// rights. A service that cannot be read is left out: it belongs to another program or
// was removed meanwhile.
func List() ([]Info, error) {
	h, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT|windows.SC_MANAGER_ENUMERATE_SERVICE)
	if err != nil {
		return nil, explain(err, "")
	}
	m := &mgr.Mgr{Handle: h}
	defer func() { _ = m.Disconnect() }()
	names, err := m.ListServices()
	if err != nil {
		return nil, explain(err, "")
	}
	var list []Info
	for _, name := range names {
		if CheckName(name) != nil {
			continue // not a name "runnel service install" accepts
		}
		s, err := openWith(h, name)
		if err != nil {
			continue
		}
		info, err := describe(s)
		_ = s.Close()
		if err == nil && info.IsRunnel() {
			list = append(list, info)
		}
	}
	slices.SortFunc(list, func(a, b Info) int { return strings.Compare(a.Name, b.Name) })
	return list, nil
}

func describe(s *mgr.Service) (Info, error) {
	name := s.Name
	st, err := s.Query()
	if err != nil {
		return Info{}, explain(err, name)
	}
	c, err := s.Config()
	if err != nil {
		return Info{}, explain(err, name)
	}
	info := Info{Name: name, DisplayName: c.DisplayName, Description: c.Description, State: stateName(st.State), Account: c.ServiceStartName,
		Command: c.BinaryPathName}
	if parts, err := windows.DecomposeCommandLine(c.BinaryPathName); err == nil && len(parts) > 0 {
		info.Exe, info.Args = parts[0], parts[1:]
	}
	switch {
	case c.StartType == mgr.StartManual:
		info.Start = StartManual
	case c.StartType == mgr.StartDisabled:
		info.Start = "disabled"
	case c.DelayedAutoStart:
		info.Start = StartDelayed
	default:
		info.Start = StartAuto
	}
	if info.Account == "" {
		info.Account = AccountLocalSystem
	}
	return info, nil
}

func stateName(s svc.State) string {
	switch s {
	case svc.Stopped:
		return "stopped"
	case svc.StartPending:
		return "starting"
	case svc.StopPending:
		return "stopping"
	case svc.Running:
		return "running"
	case svc.ContinuePending, svc.PausePending, svc.Paused:
		return "paused"
	}
	return fmt.Sprintf("unknown (%d)", s)
}

// IsService reports whether the program was started by the Service Control Manager.
func IsService() (bool, error) {
	return svc.IsWindowsService()
}

// LogDir returns the folder of the log files of services: %ProgramData%\runnel\logs.
func LogDir() string {
	return filepath.Join(programData(), "runnel", "logs")
}

// HistoryDir returns the folder of the run histories of services (ADR 0026):
// %ProgramData%\runnel\history.
func HistoryDir() string {
	return filepath.Join(programData(), "runnel", "history")
}

// TLSDir returns the folder of the self-signed certificate of services:
// %ProgramData%\runnel\tls.
func TLSDir() string {
	return filepath.Join(programData(), "runnel", "tls")
}

// TrustDir returns the folder of the plugin approvals of services (ADR 0019):
// %ProgramData%\runnel\trust.
func TrustDir() string {
	return filepath.Join(programData(), "runnel", "trust")
}

// PrepareTrustDir creates the folder of the plugin approvals of services and protects it:
// Administrators and SYSTEM may change it, everyone else (also the service account) may
// only read it. Inherited permissions are removed, so a user cannot approve a plugin for
// the service by writing the file.
func PrepareTrustDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("cannot create the folder %s: %w", dir, err)
	}
	access := []struct {
		sid  string
		mask windows.ACCESS_MASK
	}{
		{"S-1-5-32-544", windows.GENERIC_ALL},                        // Administrators
		{"S-1-5-18", windows.GENERIC_ALL},                            // SYSTEM
		{"S-1-5-11", windows.GENERIC_READ | windows.GENERIC_EXECUTE}, // Authenticated Users
		{"S-1-5-19", windows.GENERIC_READ | windows.GENERIC_EXECUTE}, // LocalService
	}
	entries := make([]windows.EXPLICIT_ACCESS, len(access))
	for i, a := range access {
		sid, err := windows.StringToSid(a.sid)
		if err != nil {
			return err
		}
		entries[i] = windows.EXPLICIT_ACCESS{
			AccessPermissions: a.mask,
			AccessMode:        windows.SET_ACCESS,
			Inheritance:       windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT,
			Trustee: windows.TRUSTEE{
				TrusteeForm:  windows.TRUSTEE_IS_SID,
				TrusteeType:  windows.TRUSTEE_IS_UNKNOWN,
				TrusteeValue: windows.TrusteeValueFromSID(sid),
			},
		}
	}
	acl, err := windows.ACLFromEntries(entries, nil)
	if err != nil {
		return fmt.Errorf("cannot set the permissions of %s: %w", dir, err)
	}
	info := windows.SECURITY_INFORMATION(windows.DACL_SECURITY_INFORMATION | windows.PROTECTED_DACL_SECURITY_INFORMATION)
	if err := windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, info, nil, nil, acl, nil); err != nil {
		return fmt.Errorf("cannot set the permissions of %s: %w", dir, err)
	}
	return nil
}

// SecretsDir returns the folder of the local secret store of services (ADR 0022, S39d2):
// %ProgramData%\runnel\secrets.
func SecretsDir() string {
	return filepath.Join(programData(), "runnel", "secrets")
}

// PrepareSecretsDir creates the folder of the local secret store of services, for
// Administrators and SYSTEM only; inherited permissions (e.g. read for all users of
// %ProgramData%) are removed. "runnel service install" lets the account of the service
// read it. An existing folder is left as it is, so that this access is kept.
func PrepareSecretsDir(dir string) error {
	if _, err := os.Stat(dir); err == nil {
		return nil
	}
	return prepareTLSDir(dir, AccountLocalSystem)
}

func programData() string {
	if base := os.Getenv("ProgramData"); base != "" {
		return base
	}
	return `C:\ProgramData`
}

// events writes to the Event Viewer; if the source cannot be opened, nothing is written.
type events struct{ l *eventlog.Log }

func (e events) Info(msg string) {
	if e.l != nil {
		_ = e.l.Info(eventInfo, msg)
	}
}

func (e events) Warn(msg string) {
	if e.l != nil {
		_ = e.l.Warning(eventWarn, msg)
	}
}

func (e events) Error(msg string) {
	if e.l != nil {
		_ = e.l.Error(eventError, msg)
	}
}

// Run runs the program as the service name until it is stopped: it calls run with a
// context that is cancelled when Windows stops the service. stopTimeout is the time
// the server needs to stop at most (announced to Windows). If run ends with an error,
// the service stops with an error, so that its recovery actions restart it.
func Run(name string, stopTimeout time.Duration, run RunFunc) error {
	l, _ := eventlog.Open(name)
	ev := events{l}
	defer func() {
		if l != nil {
			_ = l.Close()
		}
	}()
	return svc.Run(name, &handler{run: run, events: ev, stopHint: stopTimeout + 15*time.Second})
}

type handler struct {
	run      RunFunc
	events   events
	stopHint time.Duration
}

func (h *handler) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.StartPending}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- h.run(ctx, h.events) }()
	status <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case err := <-done:
			if err != nil {
				h.events.Error("the server has stopped: " + err.Error())
				return true, 1
			}
			return false, 0
		case r := <-requests:
			switch r.Cmd {
			case svc.Interrogate:
				status <- r.CurrentStatus
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending, WaitHint: waitHint(h.stopHint)}
				cancel()
				if err := <-done; err != nil {
					h.events.Error("the server has stopped: " + err.Error())
				}
				return false, 0
			}
		}
	}
}

// ReadPassword reads a password from the console without showing it; if in is not a
// console (e.g. a pipe in a script), a line is read from it.
func ReadPassword(out io.Writer, in io.Reader, prompt string) (string, error) {
	_, _ = fmt.Fprint(out, prompt)
	if f, ok := in.(*os.File); ok {
		h := windows.Handle(f.Fd())
		var mode uint32
		if windows.GetConsoleMode(h, &mode) == nil {
			if err := windows.SetConsoleMode(h, mode&^windows.ENABLE_ECHO_INPUT); err == nil {
				defer func() {
					_ = windows.SetConsoleMode(h, mode)
					_, _ = fmt.Fprintln(out)
				}()
			}
		}
	}
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && (!errors.Is(err, io.EOF) || line == "") {
		return "", fmt.Errorf("cannot read the password: %w", err)
	}
	return strings.TrimRight(line, "\r\n"), nil
}

// waitHint is the time the service manager should wait for the stop, in milliseconds
// (at most about 49 days, the largest value it takes).
func waitHint(d time.Duration) uint32 {
	return uint32(min(max(d.Milliseconds(), 0), math.MaxUint32)) //nolint:gosec // limited to the range of uint32 above
}
