package main

import (
	"fmt"
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"

	_ "go.uber.org/automaxprocs"
)

// cgroupCPU lê o CPU efetivo do cgroup (v2 ou v1).
// Retorna -1 se não houver limite ou se não estiver em container.
func cgroupCPU() float64 {
	// cgroup v2
	if data, err := os.ReadFile("/sys/fs/cgroup/cpu.max"); err == nil {
		parts := strings.Fields(strings.TrimSpace(string(data)))
		if len(parts) == 2 && parts[0] != "max" {
			quota, _ := strconv.ParseFloat(parts[0], 64)
			period, _ := strconv.ParseFloat(parts[1], 64)
			if period > 0 {
				return quota / period
			}
		}
		return -1 // sem limite
	}

	// cgroup v1 fallback
	quotaBytes, errQ := os.ReadFile("/sys/fs/cgroup/cpu/cpu.cfs_quota_us")
	periodBytes, errP := os.ReadFile("/sys/fs/cgroup/cpu/cpu.cfs_period_us")
	if errQ == nil && errP == nil {
		quota, _ := strconv.ParseFloat(strings.TrimSpace(string(quotaBytes)), 64)
		period, _ := strconv.ParseFloat(strings.TrimSpace(string(periodBytes)), 64)
		if quota > 0 && period > 0 {
			return quota / period
		}
	}

	return -1
}

func main() {
	numCPU := runtime.NumCPU()
	maxProcs := runtime.GOMAXPROCS(0)
	cgroupCPUs := cgroupCPU()

	poolNumCPU := 10 * numCPU
	poolGOMAXPROCS := 10 * maxProcs

	fmt.Println()
	fmt.Println("=== numcpu-k8s POC ===")
	fmt.Println()

	// --- Runtime ---
	fmt.Println("--- runtime ---")
	fmt.Printf("  runtime.NumCPU()      = %d   (CPUs do host)\n", numCPU)
	fmt.Printf("  runtime.GOMAXPROCS(0) = %d   (ajustado pelo automaxprocs, inteiro)\n", maxProcs)
	if cgroupCPUs > 0 {
		fmt.Printf("  cgroup CPU efetivo    = %.2f (valor real do limit)\n", cgroupCPUs)
	} else {
		fmt.Printf("  cgroup CPU efetivo    = sem limite\n")
	}
	fmt.Println()

	// --- Pool sizing ---
	fmt.Println("--- pool sizing (fator 10) ---")
	fmt.Printf("  10 * NumCPU()      = %-4d  ← usa CPUs do host (ERRADO em container)\n", poolNumCPU)
	fmt.Printf("  10 * GOMAXPROCS(0) = %-4d  ← respeita limit, mas arredonda pra inteiro\n", poolGOMAXPROCS)

	if cgroupCPUs > 0 {
		poolIdeal := int(math.Ceil(10 * cgroupCPUs))
		fmt.Printf("  10 * cgroup CPU    = %-4d  ← calculado direto do cgroup (IDEAL)\n", poolIdeal)
		fmt.Println()

		fmt.Println("--- overhead ---")
		fmt.Printf("  NumCPU vs ideal:      %dx a mais (%d vs %d)\n", poolNumCPU/poolIdeal, poolNumCPU, poolIdeal)
		if poolGOMAXPROCS != poolIdeal {
			fmt.Printf("  GOMAXPROCS vs ideal:  %.1fx a mais (%d vs %d)\n", float64(poolGOMAXPROCS)/float64(poolIdeal), poolGOMAXPROCS, poolIdeal)
		} else {
			fmt.Printf("  GOMAXPROCS vs ideal:  exato\n")
		}
	} else {
		fmt.Println()
		fmt.Println("  (sem cgroup limit — todos os valores são iguais)")
	}

	fmt.Println()

	// --- cgroup raw ---
	fmt.Println("--- cgroup raw ---")
	if data, err := os.ReadFile("/sys/fs/cgroup/cpu.max"); err == nil {
		raw := strings.TrimSpace(string(data))
		fmt.Printf("  /sys/fs/cgroup/cpu.max = %s", raw)
		parts := strings.Fields(raw)
		if len(parts) == 2 {
			fmt.Printf("  (quota=%s period=%s μs)\n", parts[0], parts[1])
		} else {
			fmt.Println()
		}
	} else {
		fmt.Println("  cgroup v2: not available")
	}
}
