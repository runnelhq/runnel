// Package system contains the actions of the namespace "system" (S97): current values of
// this computer – system.info, system.disk, system.cpu and system.memory. They only read,
// need no administrator and work under Windows and Linux; limits are checked in the
// workflow (core.check, conditions of links).
package system

import (
	"math"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/sysinfo"
)

// source is where the actions read their values: this computer, or a fake in tests.
type source interface {
	Info() (sysinfo.Info, error)
	Disk(dir string) (free, total uint64, err error)
	Drives() ([]string, error)
	CPU() (sysinfo.CPUTimes, error)
	Cores() int
	Memory() (used, total uint64, err error)
}

// thisComputer reads the values of the computer Runnel runs on.
type thisComputer struct{}

func (thisComputer) Info() (sysinfo.Info, error)                     { return sysinfo.Read() }
func (thisComputer) Disk(dir string) (free, total uint64, err error) { return sysinfo.Disk(dir) }
func (thisComputer) Drives() ([]string, error)                       { return sysinfo.Drives() }
func (thisComputer) CPU() (sysinfo.CPUTimes, error)                  { return sysinfo.CPU() }
func (thisComputer) Cores() int                                      { return sysinfo.Cores() }
func (thisComputer) Memory() (used, total uint64, err error)         { return sysinfo.Memory() }

// Register adds all actions of the namespace "system" to a registry.
func Register(r *action.Registry) {
	r.Register(infoDefinition(thisComputer{}))
	r.Register(diskDefinition(thisComputer{}))
	r.Register(cpuDefinition(thisComputer{}))
	r.Register(memoryDefinition(thisComputer{}))
}

// round rounds a percentage to one decimal place.
func round(percent float64) float64 { return math.Round(percent*10) / 10 }

// gigabytes is a size for the log.
func gigabytes(n uint64) float64 { return float64(n) / (1 << 30) }
