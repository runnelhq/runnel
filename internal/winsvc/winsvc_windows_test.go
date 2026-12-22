package winsvc

import (
	"os/user"
	"path/filepath"
	"strings"
	"testing"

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
