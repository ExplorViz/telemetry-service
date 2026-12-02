# syntax=docker/dockerfile:1

# The build stage always runs on the native platform of the build host and
# cross-compiles for the target platform. This avoids (very slow) QEMU
# emulation of the Go compiler in multi-arch builds.
FROM --platform=$BUILDPLATFORM golang:1.26 AS builder

WORKDIR /app

# Dependencies are only downloaded again if go.mod or go.sum change
COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG TARGETOS
ARG TARGETARCH
RUN --mount=type=cache,target=/root/.cache/go-build \
    GOOS=${TARGETOS} GOARCH=${TARGETARCH} CGO_ENABLED=0 go build -o /telemetry-service

FROM alpine:latest

COPY --from=builder /telemetry-service /telemetry-service

EXPOSE 8081

ENTRYPOINT ["/telemetry-service"]
