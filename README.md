# numcpu-k8s

POC to demonstrate that `runtime.NumCPU()` in Go **ignores container CPU limits** (Docker/K8s), causing wrong pool sizing and CPU throttling.

> [Leia em Portugues](README.pt-br.md)

## The problem

Many Go libraries size pools/concurrency based on `runtime.NumCPU()` (sometimes `NumCPU()`, sometimes `max(4, NumCPU())`, sometimes multiples). In containers with CPU limits, this can inflate pools and generate overhead (throttling + context switching) without you noticing.

E.g.: pgxpool sets `MaxConns` to `max(4, runtime.NumCPU())` by default.

```go
poolSize := runtime.NumCPU()
```

Inside a container with a CPU limit, `runtime.NumCPU()` returns the **host's** CPU count, not the container's. A pod with `500m` (0.5 CPU) on a 64-core node will get `NumCPU() = 64` — when the effective CPU is only 0.5.

This causes **massive CPU throttling** and unnecessary context switching.

## How K8s limits CPU

K8s uses **millicores** (`m`): `1000m = 1 CPU`, `500m = 0.5 CPU`.

Under the hood, this becomes a cgroup v2 limit (`/sys/fs/cgroup/cpu.max`):

```
cpu.max = quota period (in microseconds)

500m  → 50000 100000   → 50ms every 100ms  → 0.5 CPU
1000m → 100000 100000  → 100ms every 100ms → 1 CPU
2000m → 200000 100000  → 200ms every 100ms → 2 CPUs
```

The Go runtime **does not read** this cgroup. `NumCPU()` makes a `sched_getaffinity` syscall that returns the host's CPUs.

## POC results

Host with 10 CPUs, running with different limits:

### Comparing 3 pool sizing methods

```
                      500m (0.5 CPU)       1000m (1 CPU)       2000m (2 CPU)
                      pool   overhead      pool   overhead     pool   overhead
NumCPU()              100    20x over      100    10x over     100    5x over
GOMAXPROCS(0)          10    2x over        10    exact         20    exact
cgroup (ideal)          5    —              10    —             20    —
```

### POC output with `--cpus=0.5` (500m)

```
--- runtime ---
  runtime.NumCPU()      = 10   (host CPUs)
  runtime.GOMAXPROCS(0) = 1    (adjusted by automaxprocs, integer)
  cgroup effective CPU  = 0.50 (actual limit value)

--- pool sizing (factor 10) ---
  10 * NumCPU()      = 100   ← uses host CPUs (WRONG in container)
  10 * GOMAXPROCS(0) = 10    ← respects limit, but rounds to integer
  10 * cgroup CPU    = 5     ← calculated from cgroup (IDEAL)

--- overhead ---
  NumCPU vs ideal:      20x over (100 vs 5)
  GOMAXPROCS vs ideal:  2.0x over (10 vs 5)
```

## `NumCPU()` vs `GOMAXPROCS()` vs cgroup

| | `runtime.NumCPU()` | `runtime.GOMAXPROCS(0)` | direct cgroup |
|---|---|---|---|
| Returns | **Host** CPUs (hardware) | Go scheduler threads (integer) | Actual effective CPU (float) |
| Respects cgroup | Never | Yes (with automaxprocs) | Yes |
| Value at 500m | 10 (host) | 1 (rounded) | 0.50 (exact) |
| Value at 1000m | 10 (host) | 1 | 1.00 |
| Value at 2000m | 10 (host) | 2 | 2.00 |
| Precision | Wrong in containers | Loses precision < 1 CPU | Exact |

**Why does `GOMAXPROCS` round?** Because it represents Go scheduler execution threads — there's no such thing as half a thread. With 500m (0.5 CPU), `GOMAXPROCS=1` and cgroup throttling handles limiting to 50% of CPU time.

## The fix

### 1. Add `automaxprocs`

```diff
 import (
     "runtime"
+
+    _ "go.uber.org/automaxprocs"
 )
```

This adjusts `GOMAXPROCS` automatically based on the cgroup. Works on Docker, K8s, distroless and scratch.

### 2. Use `GOMAXPROCS(0)` instead of `NumCPU()` for pool sizing

```diff
- poolSize := 10 * runtime.NumCPU()
+ poolSize := 10 * runtime.GOMAXPROCS(0)
```

For integer CPUs (1000m, 2000m) the value is exact. For fractional ones (500m) it's slightly above ideal, but much better than `NumCPU()`.

### 3. For full precision, read cgroup directly

If you control pool sizing and need precision with fractional millicores:

```go
// Reads /sys/fs/cgroup/cpu.max (cgroup v2)
// Format: "quota period" in μs, e.g. "50000 100000" = 0.5 CPU
data, _ := os.ReadFile("/sys/fs/cgroup/cpu.max")
parts := strings.Fields(string(data))
quota, _ := strconv.ParseFloat(parts[0], 64)
period, _ := strconv.ParseFloat(parts[1], 64)
effectiveCPU := quota / period  // 0.5 for 500m
poolSize := int(math.Ceil(10 * effectiveCPU))  // 5
```

## Running the POC

### Local

```bash
go run main.go
```

### Docker

```bash
# all scenarios at once
make docker-test-all

# or individually
make docker-test-500m
make docker-test-1cpu
make docker-test-2cpu
```

### Distroless

```bash
docker build -t numcpu-k8s:distroless -f Dockerfile.distroless .
docker run --rm --cpus=0.5 numcpu-k8s:distroless
```

Works on distroless/scratch because `/sys/fs/cgroup/` is a virtual filesystem mounted by the kernel, not by the image.

### Kubernetes

```bash
make k8s-apply    # creates jobs with 500m, 1cpu, 2cpu and no limit
make k8s-logs     # shows the results
make k8s-clean    # cleans up jobs
```

## Structure

```
.
├── main.go                 # POC: prints NumCPU, GOMAXPROCS, cgroup and overhead
├── Dockerfile              # Build with alpine
├── Dockerfile.distroless   # Build with distroless
├── Makefile                # Commands to run tests
├── k8s/
│   └── deployment.yaml     # Jobs with different CPU limits
├── go.mod
└── go.sum
```
