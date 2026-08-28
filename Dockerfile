# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM golang:1.22-alpine AS build
ARG TARGETOS=linux
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/router ./cmd/router

FROM alpine:3.21
RUN addgroup -S router && adduser -S -G router router && mkdir -p /data && chown router:router /data
COPY --from=build /out/router /usr/local/bin/router
USER router
VOLUME ["/data"]
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/router"]
