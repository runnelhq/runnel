package server

import (
	"errors"
	"net/http"
	"slices"

	"github.com/runnelhq/runnel/internal/server/reply"
	"github.com/runnelhq/runnel/internal/triggers"
	"github.com/runnelhq/runnel/internal/winsvc"
)

// Services are the Windows services that run the project, as the editor shows them
// (S161). The editor only reads: what needs administrator rights is a command to copy,
// because the API has no login (B1 of the threat model).
type Services struct {
	Services []Service `json:"services"`
	// Setup is what the commands that set up a service start from; only without one.
	Setup *ServiceSetup `json:"setup,omitempty"`
}

// ServiceSetup are the values the editor proposes for "runnel service install" (S164).
type ServiceSetup struct {
	Dir string `json:"dir"`
	// Name, Port and ListenerPort are those no service of Runnel has yet.
	Name         string `json:"name"`
	Port         int    `json:"port"`
	ListenerPort int    `json:"listenerPort"`
	// Environment is that of this server (--environment), if any.
	Environment string `json:"environment,omitempty"`
	// HTTPTriggers: the project has HTTP triggers, so that their listener matters.
	HTTPTriggers bool `json:"httpTriggers,omitempty"`
}

// Service is a Windows service that runs the project.
type Service struct {
	Name string `json:"name"`
	// State is stopped, starting, running, stopping or paused.
	State string `json:"state"`
	// Start is the start type: auto, delayed, manual or disabled.
	Start       string `json:"start"`
	Account     string `json:"account"`
	Environment string `json:"environment,omitempty"`
	Port        int    `json:"port"`
	Log         string `json:"log"`
	// StartCommand and StopCommand are for a console opened as administrator.
	StartCommand string `json:"startCommand"`
	StopCommand  string `json:"stopCommand"`
	// Own: this server is the service itself (runnel service install --editor).
	Own bool `json:"-"`
}

const serviceRunning = "running"

// What the editor warns about.
const (
	// noticeNone: the services are stopped and the triggers are off in the editor.
	noticeNone = "none"
	// noticeTwice: a service and the editor both run the triggers.
	noticeTwice = "twice"
)

type servicesResponse struct {
	// Supported: the system has Windows services.
	Supported bool `json:"supported"`
	Services
	// Triggers is noticeNone or noticeTwice; empty: nothing to warn about.
	Triggers string `json:"triggers,omitempty"`
}

// handleServices lists the Windows services of the project with their state now.
func (s *Server) handleServices(w http.ResponseWriter, _ *http.Request) {
	res := servicesResponse{Services: Services{Services: []Service{}}}
	if s.services == nil {
		reply.JSON(w, http.StatusOK, res)
		return
	}
	found, err := s.services(s.proj.Dir, s.projectName)
	if errors.Is(err, winsvc.ErrNotSupported) {
		reply.JSON(w, http.StatusOK, res)
		return
	}
	if err != nil {
		reply.Err(w, err)
		return
	}
	res.Supported = true
	if found.Services != nil {
		res.Services.Services = found.Services
	} else if found.Setup != nil {
		setup := *found.Setup
		setup.HTTPTriggers = s.hasHTTPTriggers()
		res.Setup = &setup
	}
	if s.hasActiveTriggers() {
		res.Triggers = triggerNotice(res.Services.Services, s.triggers.Off(), s.proj.Environment)
	}
	reply.JSON(w, http.StatusOK, res)
}

// hasActiveTriggers reports whether a trigger of the project starts runs in the
// environment of this server.
func (s *Server) hasActiveTriggers() bool {
	for _, t := range s.triggers.List() {
		if t.Enabled && t.Inactive == "" {
			return true
		}
	}
	return false
}

func (s *Server) hasHTTPTriggers() bool {
	return slices.ContainsFunc(s.triggers.List(), func(t triggers.Info) bool { return t.Type == "http" })
}

// triggerNotice compares who runs the triggers: the services and this server, whose
// triggers are off or run in environment ("": those of all environments, ADR 0031).
func triggerNotice(services []Service, off bool, environment string) string {
	running := false
	for _, svc := range services {
		if svc.Own || svc.State == "stopped" {
			continue
		}
		running = true
		if !off && svc.State == serviceRunning && (environment == "" || svc.Environment == "" || svc.Environment == environment) {
			return noticeTwice
		}
	}
	if off && !running && len(services) > 0 {
		return noticeNone
	}
	return ""
}
