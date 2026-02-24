# numcpu-k8s

POC para demonstrar que `runtime.NumCPU()` em Go **ignora CPU limits** de containers (Docker/K8s), causando pool sizing errado e CPU throttling.

## O problema

Muitas libs Go dimensionam pools/concorrencia com base em `runtime.NumCPU()` (as vezes `NumCPU()`, as vezes `max(4, NumCPU())`, as vezes multiplos). Em containers com CPU limit, isso pode inflar pools e gerar overhead (throttling + context switch) sem voce perceber.

Ex.: pgxpool define `MaxConns` como `max(4, runtime.NumCPU())` por padrao.

```go
poolSize := runtime.NumCPU()
```

Dentro de um container com CPU limit, `runtime.NumCPU()` retorna os CPUs do **host**, nao do container. Um pod com `500m` (0.5 CPU) num node de 64 cores vai receber `NumCPU() = 64` — quando o CPU efetivo e apenas 0.5.

Isso causa **CPU throttling massivo** e context switch desnecessario.

## Como o K8s limita CPU

K8s usa **millicores** (`m`): `1000m = 1 CPU`, `500m = 0.5 CPU`.

Internamente, isso vira um limit no cgroup v2 (`/sys/fs/cgroup/cpu.max`):

```
cpu.max = quota period (em microsegundos)

500m  → 50000 100000   → 50ms a cada 100ms  → 0.5 CPU
1000m → 100000 100000  → 100ms a cada 100ms → 1 CPU
2000m → 200000 100000  → 200ms a cada 100ms → 2 CPUs
```

O Go runtime **não lê** esse cgroup. `NumCPU()` faz uma syscall `sched_getaffinity` que retorna os CPUs do host.

## Resultados da POC

Host com 10 CPUs, rodando com diferentes limits:

### Comparativo dos 3 métodos de pool sizing

```
                      500m (0.5 CPU)       1000m (1 CPU)       2000m (2 CPU)
                      pool   overhead      pool   overhead     pool   overhead
NumCPU()              100    20x a mais    100    10x a mais   100    5x a mais
GOMAXPROCS(0)          10    2x a mais      10    exato         20    exato
cgroup (ideal)          5    —              10    —             20    —
```

### Output da POC com `--cpus=0.5` (500m)

```
--- runtime ---
  runtime.NumCPU()      = 10   (CPUs do host)
  runtime.GOMAXPROCS(0) = 1    (ajustado pelo automaxprocs, inteiro)
  cgroup CPU efetivo    = 0.50 (valor real do limit)

--- pool sizing (fator 10) ---
  10 * NumCPU()      = 100   ← usa CPUs do host (ERRADO em container)
  10 * GOMAXPROCS(0) = 10    ← respeita limit, mas arredonda pra inteiro
  10 * cgroup CPU    = 5     ← calculado direto do cgroup (IDEAL)

--- overhead ---
  NumCPU vs ideal:      20x a mais (100 vs 5)
  GOMAXPROCS vs ideal:  2.0x a mais (10 vs 5)
```

## `NumCPU()` vs `GOMAXPROCS()` vs cgroup

| | `runtime.NumCPU()` | `runtime.GOMAXPROCS(0)` | cgroup direto |
|---|---|---|---|
| O que retorna | CPUs do **host** | Threads do Go scheduler (inteiro) | CPU efetivo real (float) |
| Respeita cgroup | Nunca | Sim (com automaxprocs) | Sim |
| Valor com 500m | 10 (host) | 1 (arredondado) | 0.50 (exato) |
| Valor com 1000m | 10 (host) | 1 | 1.00 |
| Valor com 2000m | 10 (host) | 2 | 2.00 |
| Precisão | Errado em container | Perde precisão < 1 CPU | Exato |

**Por que `GOMAXPROCS` arredonda?** Porque representa threads de execução do Go scheduler — não existe meia thread. Com 500m (0.5 CPU), `GOMAXPROCS=1` e o cgroup throttling cuida de limitar a 50% do tempo.

## A solução

### 1. Adicionar `automaxprocs`

```diff
 import (
     "runtime"
+
+    _ "go.uber.org/automaxprocs"
 )
```

Isso ajusta `GOMAXPROCS` automaticamente baseado no cgroup. Funciona em Docker, K8s, distroless e scratch.

### 2. Usar `GOMAXPROCS(0)` em vez de `NumCPU()` para pool sizing

```diff
- poolSize := 10 * runtime.NumCPU()
+ poolSize := 10 * runtime.GOMAXPROCS(0)
```

Para CPUs inteiros (1000m, 2000m) o valor é exato. Para fracionários (500m) fica um pouco acima do ideal, mas muito melhor que `NumCPU()`.

### 3. Para precisão total, ler o cgroup direto

Se você controla o pool sizing e precisa de precisão com millicores fracionários:

```go
// Lê /sys/fs/cgroup/cpu.max (cgroup v2)
// Formato: "quota period" em μs, ex: "50000 100000" = 0.5 CPU
data, _ := os.ReadFile("/sys/fs/cgroup/cpu.max")
parts := strings.Fields(string(data))
quota, _ := strconv.ParseFloat(parts[0], 64)
period, _ := strconv.ParseFloat(parts[1], 64)
cpuEfetivo := quota / period  // 0.5 para 500m
poolSize := int(math.Ceil(10 * cpuEfetivo))  // 5
```

## Rodar a POC

### Local

```bash
go run main.go
```

### Docker

```bash
# todos os cenários de uma vez
make docker-test-all

# ou individualmente
make docker-test-500m
make docker-test-1cpu
make docker-test-2cpu
```

### Distroless

```bash
docker build -t numcpu-k8s:distroless -f Dockerfile.distroless .
docker run --rm --cpus=0.5 numcpu-k8s:distroless
```

Funciona em distroless/scratch porque `/sys/fs/cgroup/` é um filesystem virtual montado pelo kernel, não pela imagem.

### Kubernetes

```bash
make k8s-apply    # cria jobs com 500m, 1cpu, 2cpu e sem limite
make k8s-logs     # mostra os resultados
make k8s-clean    # limpa os jobs
```

## Estrutura

```
.
├── main.go                 # POC: printa NumCPU, GOMAXPROCS, cgroup e overhead
├── Dockerfile              # Build com alpine
├── Dockerfile.distroless   # Build com distroless
├── Makefile                # Comandos para rodar testes
├── k8s/
│   └── deployment.yaml     # Jobs com diferentes CPU limits
├── go.mod
└── go.sum
```
