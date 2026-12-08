# Multi-stage Dockerfile building mofrp-master (with embedded React UI) and mofrp-node
FROM node:22-alpine AS web-builder
WORKDIR /src
COPY package.json ./
COPY packages/shared ./packages/shared
COPY apps/web ./apps/web
COPY apps/desktop/package.json ./apps/desktop/package.json
RUN npm install && npm run build:web

FROM golang:1.25-alpine AS go-builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY pkg ./pkg
COPY --from=web-builder /src/internal/master/api/webui_dist ./internal/master/api/webui_dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/mofrp-master ./cmd/master && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/mofrp-node ./cmd/node && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/mofrp-client ./cmd/client

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app
COPY --from=go-builder /out/* /app/
EXPOSE 7500 7000 8080 8443
ENTRYPOINT ["/app/mofrp-master"]
