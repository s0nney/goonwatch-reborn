# syntax=docker/dockerfile:1

FROM golang:1.27-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOTOOLCHAIN=auto
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go build -trimpath -ldflags="-s -w" -o /out/goonwatch ./cmd/goonwatch

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/goonwatch /goonwatch
ENV CONFIG_PATH=/config/config.yaml
ENTRYPOINT ["/goonwatch"]
