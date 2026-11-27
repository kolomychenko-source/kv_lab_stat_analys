// Package sysinfo — сведения о ресурсах хоста/контейнера для эндпоинта log-export/status.
package sysinfo

import (
	"math"
	"runtime"
)

type CPU struct {
	Percent float64 `json:"percent"`
	Cores   int     `json:"cores"`
}

type RAM struct {
	TotalMB   float64 `json:"total_mb"`
	UsedMB    float64 `json:"used_mb"`
	Percent   float64 `json:"percent"`
	ProcessMB float64 `json:"process_mb"`
}

type Disk struct {
	Path    string  `json:"path"`
	TotalGB float64 `json:"total_gb"`
	UsedGB  float64 `json:"used_gb"`
	Percent float64 `json:"percent"`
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
	r.CPU.Cores = runtime.NumCPU()
	r.RAM.ProcessMB = round(float64(ms.Sys)/1024/1024, 1)
	gatherOS(&r)
	return r
}
