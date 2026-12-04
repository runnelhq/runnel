package winsvc

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestAccounts(t *testing.T) {
	for _, c := range []struct {
		in, want string
		password bool
	}{
		{"", AccountLocalService, false},
		{"LocalService", AccountLocalService, false},
		{`NT AUTHORITY\LocalService`, AccountLocalService, false},
		{"networkservice", AccountNetworkService, false},
		{"LocalSystem", AccountLocalSystem, false},
		{`CORP\svc-runnel`, `CORP\svc-runnel`, true},
		{`.\runnel`, `.\runnel`, true},
		{`CORP\runnel$`, `CORP\runnel$`, false},
	} {
		if got := NormalizeAccount(c.in); got != c.want || NeedsPassword(c.in) != c.password {
			t.Errorf("%q: %q, password %v", c.in, got, NeedsPassword(c.in))
		}
	}
}

func TestChecks(t *testing.T) {
	for _, name := range []string{"runnel", "runnel-import", "R_2"} {
		if err := CheckName(name); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}
	for _, name := range []string{"", "2runnel", "run nel", `a\b`, strings.Repeat("a", 65)} {
		if err := CheckName(name); err == nil {
			t.Errorf("%q accepted", name)
		}
	}
	if CheckStart("delayed") != nil || CheckStart("boot") == nil {
		t.Error("CheckStart")
	}
}

// Installing again compares the wanted service with the installed one (S85).
func TestChanges(t *testing.T) {
	c := Config{Name: "runnel", DisplayName: "Runnel", Description: "Runnel server for the project D:\\flows (http://127.0.0.1:7300)",
		Exe: `C:\Tools\runnel.exe`, Args: []string{"service", "run", "--name", "runnel", `D:\flows`}, Account: "localservice", Start: StartDelayed}
	i := Info{Name: "runnel", DisplayName: c.DisplayName, Description: c.Description, Start: StartDelayed, Account: `NT AUTHORITY\LocalService`,
		Exe: `c:\tools\RUNNEL.exe`, Args: slices.Clone(c.Args)}
	if got := Changes(i, c); len(got) != 0 {
		t.Errorf("same service: %v", got)
	}
	c.Account, c.Start, c.Exe = "NetworkService", "", `C:\New\runnel.exe`
	c.Args = append(slices.Clone(c.Args[:4]), "--environment", "prod", `D:\flows`)
	c.Description = "other"
	if got := strings.Join(Changes(i, c), ", "); got != "program, options, account, description" {
		t.Errorf("changes %q", got)
	}
	if !i.IsRunnel() || (Info{Args: []string{"run"}}).IsRunnel() || (Info{}).IsRunnel() {
		t.Error("IsRunnel")
	}
	if !errors.Is(NotInstalledError{Name: "x"}, ErrNotInstalled) || (NotInstalledError{Name: "x"}).Error() != `service "x" is not installed (install it with "runnel service install")` {
		t.Error("NotInstalledError")
	}
}
