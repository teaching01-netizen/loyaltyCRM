FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package*.json ./
RUN npm ci
COPY web/ ./
RUN npm run build && test -z "$(find ../webui/dist -name '*.map' -print -quit)"

FROM golang:1.26.12-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY cmd/ cmd/
COPY db/ db/
COPY internal/ internal/
COPY webui/embed.go webui/
COPY --from=web /src/webui/dist webui/dist
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -ldflags="-s -w" -o /out/ ./cmd/api ./cmd/migrate ./cmd/seed

# The upstream signature image is amd64 only. Copy data, never executables.
FROM --platform=linux/amd64 clamav/clamav:stable AS signatures

FROM alpine:3.25
RUN apk add --no-cache ca-certificates tzdata clamav-daemon clamav-clamdscan && rm /var/log/apk.log
COPY --from=signatures /var/lib/clamav/ /var/lib/clamav/
COPY deploy/clamd.conf /etc/clamav/clamd.conf
COPY deploy/start deploy/checkin-scan /usr/local/bin/
RUN sha256sum /var/lib/clamav/main.cvd /var/lib/clamav/daily.cvd /var/lib/clamav/bytecode.cvd > /etc/clamav/signatures.sha256
USER 65534:65534
ENV APP_ENV=prod MEDIA_SCAN_CMD=checkin-scan
RUN test -w /tmp && test -r /usr/share/zoneinfo/Asia/Bangkok && checkin-scan --check-db
COPY --from=build /out/ /usr/local/bin/
EXPOSE 8080
CMD ["/usr/local/bin/start"]
