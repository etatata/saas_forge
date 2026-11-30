FROM golang:1.25-bookworm AS build
ARG API_COMMAND
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN test "$API_COMMAND" = user-api -o "$API_COMMAND" = admin-api -o "$API_COMMAND" = saasforge-worker -o "$API_COMMAND" = saasforge-migrate && CGO_ENABLED=0 go build -o /api ./cmd/$API_COMMAND
FROM debian:bookworm-slim
ARG API_COMMAND
RUN if [ "$API_COMMAND" = "saasforge-worker" ]; then apt-get update && apt-get install -y --no-install-recommends ffmpeg && rm -rf /var/lib/apt/lists/*; fi
COPY --from=build /api /app/api
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
USER 65532:65532
ENTRYPOINT ["/app/api"]
