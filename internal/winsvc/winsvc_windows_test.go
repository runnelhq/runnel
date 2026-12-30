package winsvc

import (
	"errors"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The folder of the certificate is open to the accounts of all Runnel services, not only
// to that of the service installed last, and to no other user.
func TestPrepareTLSDirAccounts(t *testing.T) {
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "tls")
	// The current user as well, so that the test can remove the folder.
	if err := prepareTLSDir(dir, AccountLocalService, AccountNetworkService, AccountLocalSystem, AccountLocalService, me.Username); err != nil {
		t.Fatal(err)
	}
	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	sddl := sd.String()
	for _, want := range []string{"D:P", ";;;LS)", ";;;NS)", ";;;SY)", ";;;BA)"} {
		if !strings.Contains(sddl, want) {
			t.Errorf("permissions %s without %s", sddl, want)
		}
	}
	if strings.Contains(sddl, ";;;BU)") || strings.Contains(sddl, ";;;AU)") {
		t.Errorf("permissions %s for all users", sddl)
	}
}

// Services of other programs do not count.
func TestOtherAccounts(t *testing.T) {
	m, err := connect()
	if err != nil {
		t.Skipf("no access to the services: %v", err)
	}
	defer func() { _ = m.Disconnect() }()
	if accounts := otherAccounts(m, DefaultName); len(accounts) != 0 {
		t.Errorf("accounts %v", accounts)
	}
}

// Reading the state of a service works without administrator rights. The runner of the CI
// is an administrator, so the test gives them up for its thread.
func TestStatusWithoutAdministrator(t *testing.T) {
	asUser(t)
	if err := CheckRights(); err == nil {
		t.Fatal("the thread still has administrator rights")
	}
	info, err := Status("EventLog")
	if err != nil {
		t.Fatal(err)
	}
	if info.State != "running" || info.Start != StartAuto || info.Account == "" || info.Exe == "" {
		t.Errorf("status %+v", info)
	}
	if _, err := Status("runnel-no-such-service"); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("unknown service: %v", err)
	}
	// The list holds only services of Runnel; EventLog is none.
	list, err := List()
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range list {
		if !i.IsRunnel() {
			t.Errorf("listed %+v", i)
		}
	}
}

// asUser runs the rest of the test with the token a program gets that was not started
// "as administrator".
func asUser(t *testing.T) {
	t.Helper()
	const luaToken = 0x4 // LUA_TOKEN
	var own, limited, thread windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ALL_ACCESS, &own); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = own.Close() }()
	create := windows.NewLazySystemDLL("advapi32.dll").NewProc("CreateRestrictedToken")
	if r, _, err := create.Call(uintptr(own), luaToken, 0, 0, 0, 0, 0, 0, uintptr(unsafe.Pointer(&limited))); r == 0 {
		t.Fatal(err)
	}
	defer func() { _ = limited.Close() }()
	if err := windows.DuplicateTokenEx(limited, windows.TOKEN_IMPERSONATE|windows.TOKEN_QUERY, nil, windows.SecurityImpersonation, windows.TokenImpersonation, &thread); err != nil {
		t.Fatal(err)
	}
	runtime.LockOSThread()
	if err := windows.SetThreadToken(nil, thread); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = windows.RevertToSelf()
		_ = thread.Close()
		runtime.UnlockOSThread()
	})
}
