FROM alpine:3.22
RUN apk add --no-cache ffmpeg font-noto-cjk
COPY --chmod=0555 compose.sh /usr/local/bin/saasforge-compose
# Runtime commands are passed as argument arrays by the local validation adapter.
# Its run options disable network, writes, privileges and unbounded resources.
