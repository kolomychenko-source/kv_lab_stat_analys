// Package sysinfo — сведения о ресурсах хоста/контейнера для эндпоинта log-export/status.
package sysinfo

import (
	"math"
	"runtime"
)

// Поля совпадают с эталонным форматом КВАНИТОРИГ (resources.cpu/ram/disk).
type CPU struct {
	UsagePercent float64 `json:"usage_percent"`
	CoreCount    int     `json:"core_count"`
}

type RAM struct {
	TotalMB      int64   `json:"total_mb"`
	UsedMB       int64   `json:"used_mb"`
	FreeMB       int64   `json:"free_mb"`
	AvailableMB  int64   `json:"available_mb"`
	UsagePercent float64 `json:"usage_percent"`
	ProcessMB    float64 `json:"process_mb"`
}

type Disk struct {
	TotalMB      int64   `json:"total_mb"`
	UsedMB       int64   `json:"used_mb"`
	FreeMB       int64   `json:"free_mb"`
	UsagePercent float64 `json:"usage_percent"`
	Path         string  `json:"path"`
}

type Resources struct {
	CPU        CPU  `json:"cpu"`
	RAM        RAM  `json:"ram"`
	Disk       Disk `json:"disk"`
	Goroutines int  `json:"goroutines"`
}

func round(v float64, d int) float64 {
	p := math.Pow(10, float64(d))
	return math.Round(v*p) / p
}

// Gather собирает сведения о ресурсах (на Linux — из /proc и statfs; на других ОС — только процесс).
func Gather() Resources {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	r := Resources{Goroutines: runtime.NumGoroutine()}
	r.CPU.CoreCount = runtime.NumCPU()
	r.RAM.ProcessMB = round(float64(ms.Sys)/1024/1024, 1)
	gatherOS(&r)
	return r
}
