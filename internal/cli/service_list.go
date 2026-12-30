package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/runnelhq/runnel/internal/server"
	"github.com/runnelhq/runnel/internal/winsvc"
)

// projectServices finds the Windows services of a project for the editor of the server c
// (S161); list returns all services of Runnel.
func projectServices(list func() ([]winsvc.Info, error), c serveConfig) func(dir, project string) (server.Services, error) {
	return func(dir, project string) (server.Services, error) {
		all, err := list()
		if err != nil {
			return server.Services{}, err
		}
		own := ""
		if c.Service != nil {
			own = c.Service.Name
		}
		var found server.Services
		for _, info := range all {
			st := statusOf(info, winsvc.LogDir())
			if !sameFolder(st.Project, dir) {
				continue
			}
			found.Services = append(found.Services, server.Service{Name: st.Name, State: st.State, Start: st.Start, Account: shortAccount(st.Account),
				Environment: st.Options["environment"], Port: servicePortOf(st), Log: st.Log, Own: st.Name == own,
				StartCommand: "runnel service start" + nameOpt(st.Name), StopCommand: "runnel service stop" + nameOpt(st.Name)})
		}
		if len(found.Services) == 0 {
			name, port := freeService(all, project, c.Port)
			found.Install = installCommand(name, port, len(all) > 0, c.Environment, dir)
			found.Start = "runnel service start" + nameOpt(name)
		}
		return found, nil
	}
}

// shortAccount returns the name of a built-in account as --account takes it, e.g.
// LocalService for NT AUTHORITY\LocalService; other accounts stay as they are.
func shortAccount(account string) string {
	for _, short := range []string{"LocalService", "NetworkService", "LocalSystem"} {
		if strings.EqualFold(account, winsvc.NormalizeAccount(short)) {
			return short
		}
	}
	return account
}

// sameFolder reports whether a service runs the project in dir, also when its command
// line writes the folder in another way (case, a network drive, a link).
func sameFolder(project, dir string) bool {
	if project == "" {
		return false
	}
	if strings.EqualFold(filepath.Clean(project), filepath.Clean(dir)) {
		return true
	}
	a, err := os.Stat(project)
	if err != nil {
		return false
	}
	b, err := os.Stat(dir)
	return err == nil && os.SameFile(a, b)
}

// servicePortOf returns the port of a service: --port, else the default.
func servicePortOf(st serviceStatus) int {
	if port, err := strconv.Atoi(st.Options["port"]); err == nil {
		return port
	}
	return DefaultPort
}

// notInName are the characters a service name must not have.
var notInName = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

// freeService proposes a name and a port for a new service that no service of Runnel has;
// the port is not that of this server either.
func freeService(all []winsvc.Info, project string, ownPort int) (name string, port int) {
	names, ports := map[string]bool{}, map[int]bool{ownPort: true}
	for _, info := range all {
		names[strings.ToLower(info.Name)] = true
		ports[servicePortOf(statusOf(info, ""))] = true
	}
	name = winsvc.DefaultName
	if names[name] {
		base := strings.Trim(notInName.ReplaceAllString(project, "-"), "-")
		if winsvc.CheckName(base) != nil {
			base = winsvc.DefaultName
		}
		name = base
		for i := 2; names[strings.ToLower(name)]; i++ {
			name = base + "-" + strconv.Itoa(i)
		}
	}
	port = DefaultPort
	for ports[port] {
		port += 10
	}
	return name, port
}

// installCommand is the command line that installs a service for dir. Next to other
// services it gets its own listener for HTTP triggers, since the default is taken.
func installCommand(name string, port int, others bool, environment, dir string) string {
	args := []string{"runnel", "service", "install"}
	if name != winsvc.DefaultName {
		args = append(args, "--name", name)
	}
	if port != DefaultPort {
		args = append(args, "--port", strconv.Itoa(port))
	}
	if others {
		args = append(args, "--triggers", "127.0.0.1:"+strconv.Itoa(port+1))
	}
	if environment != "" {
		args = append(args, "--environment", environment)
	}
	return commandLine(append(args, dir)...)
}
