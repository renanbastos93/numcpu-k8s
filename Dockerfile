FROM golang:1.23-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY main.go .
RUN go build -o numcpu-k8s .

FROM alpine:3.20
COPY --from=builder /app/numcpu-k8s /numcpu-k8s
ENTRYPOINT ["/numcpu-k8s"]
