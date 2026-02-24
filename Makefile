.PHONY: run build docker-build docker-test-all docker-test-unlimited docker-test-500m docker-test-1cpu docker-test-2cpu k8s-apply k8s-logs k8s-clean

IMAGE := numcpu-k8s:latest

# --- Local ---
run:
	go run main.go

build:
	go build -o numcpu-k8s .

# --- Docker ---
docker-build:
	docker build -t $(IMAGE) .

docker-test-unlimited: docker-build
	@echo "\n=== Docker: SEM limite de CPU ==="
	docker run --rm $(IMAGE)

docker-test-500m: docker-build
	@echo "\n=== Docker: --cpus=0.5 (equivale a 500m no K8s) ==="
	docker run --rm --cpus=0.5 $(IMAGE)

docker-test-1cpu: docker-build
	@echo "\n=== Docker: --cpus=1 ==="
	docker run --rm --cpus=1 $(IMAGE)

docker-test-2cpu: docker-build
	@echo "\n=== Docker: --cpus=2 ==="
	docker run --rm --cpus=2 $(IMAGE)

docker-test-all: docker-test-unlimited docker-test-500m docker-test-1cpu docker-test-2cpu

# --- Kubernetes (requer kind/minikube) ---
k8s-apply:
	kubectl apply -f k8s/deployment.yaml

k8s-logs:
	@echo "\n=== numcpu-unlimited ===" && kubectl logs job/numcpu-unlimited 2>/dev/null || echo "(not ready)"
	@echo "\n=== numcpu-500m ===" && kubectl logs job/numcpu-500m 2>/dev/null || echo "(not ready)"
	@echo "\n=== numcpu-1cpu ===" && kubectl logs job/numcpu-1cpu 2>/dev/null || echo "(not ready)"
	@echo "\n=== numcpu-2cpu ===" && kubectl logs job/numcpu-2cpu 2>/dev/null || echo "(not ready)"

k8s-clean:
	kubectl delete -f k8s/deployment.yaml --ignore-not-found

# === numcpu-k8s POC ===

# runtime.NumCPU()      = 10
# runtime.GOMAXPROCS(0) = 10
# PoolSize (10 * NumCPU)= 100