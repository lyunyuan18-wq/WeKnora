FROM golang:1.24-bookworm AS build
WORKDIR /src
ENV GOPROXY=https://goproxy.cn,direct \
    GOFLAGS=-mod=mod
COPY go.mod go.sum* ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -o /out/minidemo ./cmd/server

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY --from=build /out/minidemo /app/minidemo
EXPOSE 18080
ENTRYPOINT ["/app/minidemo"]
