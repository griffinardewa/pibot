package monitor

import (
	"os"
	goruntime "runtime"
	"syscall"
	"unsafe"
)

// HostStats captures lightweight host OS and disk telemetry for the Owner server.
type HostStats struct {
	OS            string  `json:"os"`
	Arch          string  `json:"arch"`
	Hostname      string  `json:"hostname"`
	NumCPU        int     `json:"num_cpu"`
	GoVersion     string  `json:"go_version"`
	Goroutines    int     `json:"goroutines"`
	AllocMB       float64 `json:"alloc_mb"`
	SysMB         float64 `json:"sys_mb"`
	DiskTotalGB   float64 `json:"disk_total_gb"`
	DiskFreeGB    float64 `json:"disk_free_gb"`
	DiskUsedPct   float64 `json:"disk_used_pct"`
	DiskPath      string  `json:"disk_path"`
}

// CollectHostStats gathers current host runtime and disk usage metrics without heavy CGO dependencies.
func CollectHostStats(path string) HostStats {
	if path == "" {
		if cwd, err := os.Getwd(); err == nil {
			path = cwd
		} else {
			path = "."
		}
	}
	hostname, _ := os.Hostname()
	var m goruntime.MemStats
	goruntime.ReadMemStats(&m)

	hs := HostStats{
		OS:         goruntime.GOOS,
		Arch:       goruntime.GOARCH,
		Hostname:   hostname,
		NumCPU:     goruntime.NumCPU(),
		GoVersion:  goruntime.Version(),
		Goroutines: goruntime.NumGoroutine(),
		AllocMB:    float64(m.Alloc) / (1024 * 1024),
		SysMB:      float64(m.Sys) / (1024 * 1024),
		DiskPath:   path,
	}

	if total, free, ok := diskSpaceWindows(path); ok && total > 0 {
		hs.DiskTotalGB = float64(total) / (1024 * 1024 * 1024)
		hs.DiskFreeGB = float64(free) / (1024 * 1024 * 1024)
		hs.DiskUsedPct = float64(total-free) * 100.0 / float64(total)
	}
	return hs
}

func diskSpaceWindows(path string) (total, free uint64, ok bool) {
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	getDiskFreeSpaceEx := kernel32.NewProc("GetDiskFreeSpaceExW")
	ptr, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, false
	}
	var freeBytes, totalBytes, totalFreeBytes uint64
	r1, _, _ := getDiskFreeSpaceEx.Call(
		uintptr(unsafe.Pointer(ptr)),
		uintptr(unsafe.Pointer(&freeBytes)),
		uintptr(unsafe.Pointer(&totalBytes)),
		uintptr(unsafe.Pointer(&totalFreeBytes)),
	)
	if r1 == 0 {
		return 0, 0, false
	}
	return totalBytes, freeBytes, true
}
