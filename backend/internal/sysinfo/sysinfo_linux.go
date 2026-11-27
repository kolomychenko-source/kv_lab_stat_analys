//go:build linux

package sysinfo

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func readCPU() (idle, total uint64, ok bool) {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	if !sc.Scan() {
		return 0, 0, false
	}
	fields := strings.Fields(sc.Text())
	if len(fields) < 5 || fields[0] != "cpu" {
		return 0, 0, false
	}
	for i, v := range fields[1:] {
		n, _ := strconv.ParseUint(v, 10, 64)
		total += n
		if i == 3 || i == 4 { // idle + iowait
			idle += n
		}
	}
	return idle, total, true
}

func gatherOS(r *Resources) {
	if i1, t1, ok := readCPU(); ok {
		time.Sleep(200 * time.Millisecond)
		if i2, t2, ok := readCPU(); ok && t2 > t1 {
			r.CPU.Percent = round(100*(1-float64(i2-i1)/float64(t2-t1)), 1)
		}
	}
	if f, err := os.Open("/proc/meminfo"); err == nil {
		vals := map[string]float64{}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			p := strings.Fields(sc.Text())
			if len(p) >= 2 {
				n, _ := strconv.ParseFloat(p[1], 64)
				vals[strings.TrimSuffix(p[0], ":")] = n // кБ
			}
		}
		f.Close()
		if tot := vals["MemTotal"]; tot > 0 {
			used := tot - vals["MemAvailable"]
			r.RAM.TotalMB = round(tot/1024, 1)
			r.RAM.UsedMB = round(used/1024, 1)
			r.RAM.Percent = round(100*used/tot, 1)
		}
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs("/", &st); err == nil && st.Blocks > 0 {
		total := float64(st.Blocks) * float64(st.Bsize)
		free := float64(st.Bavail) * float64(st.Bsize)
		r.Disk = Disk{Path: "/", TotalGB: round(total/1e9, 2), UsedGB: round((total-free)/1e9, 2), Percent: round(100*(total-free)/total, 1)}
	}
}
