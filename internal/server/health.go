package server

import (
	"net/http"

	"github.com/runnelhq/runnel/internal/server/health"
)

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	health.Write(w, s.health())
}

func (s *Server) handleMetrics(w http.ResponseWriter, _ *http.Request) {
	m := s.runs.Metrics()
	health.WriteMetrics(w, s.health(), &m)
}

// health collects the state of the server for GET /health and GET /metrics (S43).
func (s *Server) health() health.Report {
	folder, folderErr := s.triggers.Folder()
	return health.Build(health.State{
		Now: s.now(), Started: s.started,
		Project:     health.Project{Name: s.projectName, Dir: s.proj.Dir},
		Environment: s.proj.Environment,
		Triggers:    s.triggers.List(), SchedulerRunning: s.triggers.Running(), SchedulerOff: s.triggers.Off(),
		Problems: s.editAPI.Response(s.triggers.Problems()).Problems,
		Runs:     s.runs.Health(), OnErrorQueue: s.onError.Len(),
		History: s.history, HistoryErr: s.historyErr,
		DataDir: s.dataDir, DiskFree: s.diskFree,
		Folder: folder, FolderErr: folderErr,
		TriggerListen: s.triggerListen, TriggerAddress: s.triggers.HTTPAddress(), TriggerTLS: s.triggerTLS,
	})
}
