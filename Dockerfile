FROM alpine:3.25

WORKDIR /app

ARG TARGETARCH
ARG BINARY_SOURCE_DIR=dist

RUN apk upgrade --no-cache && \
    apk add --no-cache ca-certificates tzdata wget && \
    addgroup -S app && \
    adduser -S app -G app && \
    mkdir -p /data /data/certificates && \
    chown -R app:app /app /data

COPY ${BINARY_SOURCE_DIR}/portlyn-linux-${TARGETARCH} /app/server
RUN chmod +x /app/server && ln -s /app/server /usr/local/bin/portlyn

ENV DATABASE_PATH=/data/portlyn.db CERTIFICATE_STORAGE_DIR=/data/certificates

USER app

EXPOSE 8080 80 443 51820/udp

HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=5 CMD wget -qO- http://127.0.0.1:8080/readyz >/dev/null || exit 1

ENTRYPOINT ["/app/server"]
