package health

import (
	"slices"
	"strings"
)

// Worse lists what after reports about the scheduler, the trigger files and the run
// history and before did not. Failed runs, the disk and the certificate do not count: they
// have other reasons than another version of the server.
func Worse(before, after Report) []string {
	var found []string
	for _, name := range []string{"scheduler", "history"} {
		was, is := before.find(name), after.find(name)
		if rank(is.Status) > rank(was.Status) {
			found = append(found, is.Message)
		}
	}
	known := ProblemFiles(before.Scheduler.Problems)
	files := slices.DeleteFunc(ProblemFiles(after.Scheduler.Problems), func(f string) bool { return slices.Contains(known, f) })
	if len(files) > 0 {
		found = append(found, "trigger files with new errors, not loaded: "+strings.Join(files, ", "))
	}
	return found
}

func (h Report) find(name string) Check {
	for _, c := range h.Checks {
		if c.Name == name {
			return c
		}
	}
	return Check{}
}
