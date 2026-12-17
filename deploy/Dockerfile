# syntax=docker/dockerfile:1
# GNC NMS: one static binary with the web UI embedded.
# Build from the repository root:  docker build -f deploy/Dockerfile .

FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run typecheck && npm run build

FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY web/embed.go web/
COPY --from=web /src/web/dist/ web/dist/
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/gncnms ./cmd/gncnms

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/gncnms /usr/local/bin/gncnms
# Runs as uid 65532. ICMP uses unprivileged datagram sockets, which need
# net.ipv4.ping_group_range to include that group (set in docker-compose.yml).
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/gncnms"]
CMD ["server"]
