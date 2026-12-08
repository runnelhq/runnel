package main

import (
	"os"
	"sync"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// processMemoryCounters is PROCESS_MEMORY_COUNTERS of the Windows API.
type processMemoryCounters struct {
	cb                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
}

var procGetProcessMemoryInfo = windows.NewLazySystemDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")

// watchMemory returns a function that gives the peak working set of the process, the
// "Peak working set" of the Task Manager. It is read while the process runs, the
// last value before it ended counts.
func watchMemory(t *testing.T, p *os.Process) func(*os.ProcessState) uint64 {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_VM_READ, false, uint32(p.Pid))
	if err != nil {
		t.Fatalf("open process: %v", err)
	}
	var (
		mu   sync.Mutex
		peak uint64
		stop = make(chan struct{})
		done = make(chan struct{})
	)
	read := func() {
		c := processMemoryCounters{cb: uint32(unsafe.Sizeof(processMemoryCounters{}))}
		if r, _, _ := procGetProcessMemoryInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&c)), uintptr(c.cb)); r != 0 {
			mu.Lock()
			peak = max(peak, uint64(c.PeakWorkingSetSize))
			mu.Unlock()
		}
	}
	go func() {
		defer close(done)
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		for {
			read()
			select {
			case <-stop:
				return
			case <-tick.C:
			}
		}
	}()
	return func(*os.ProcessState) uint64 {
		close(stop)
		<-done
		read() // the counters stay readable while the handle is open
		_ = windows.CloseHandle(h)
		mu.Lock()
		defer mu.Unlock()
		return peak
	}
}
