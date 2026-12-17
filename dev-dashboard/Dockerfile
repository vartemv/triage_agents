FROM alpine:3.20

RUN apk add --no-cache curl bash ca-certificates

RUN curl -sSL https://raw.githubusercontent.com/diagridio/dev-dashboard/main/scripts/install.sh | sh \
    && mv /root/.local/bin/diagrid-dev-dashboard /usr/local/bin/diagrid-dev-dashboard

EXPOSE 9090
ENTRYPOINT ["diagrid-dev-dashboard", "--bind", "0.0.0.0", "--port", "9191"]
