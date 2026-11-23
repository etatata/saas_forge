FROM golang:1.25-alpine AS build
ARG COMMAND
WORKDIR /src
COPY backend/go.mod backend/go.sum ./backend/
WORKDIR /src/backend
RUN go mod download
COPY backend ./
RUN CGO_ENABLED=0 go build -o /out/service ./cmd/${COMMAND}

FROM alpine:3.22
COPY --from=build /out/service /usr/local/bin/service
EXPOSE 8080 8081
ENTRYPOINT ["/usr/local/bin/service"]
