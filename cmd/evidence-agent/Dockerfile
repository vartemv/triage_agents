# --- build ---

FROM golang:1.26.11-alpine AS build

WORKDIR /app

COPY go.mod go.sum ./

RUN go mod download
COPY cmd /app/cmd
COPY internal /app/internal

RUN CGO_ENABLED=0 go build -o /app/bin/evidence-agent ./cmd/evidence-agent

# --- runtime ---

FROM alpine:3.20
RUN apk add --no-cache ca-certificates
COPY --from=build /app/bin/evidence-agent ./evidence-agent

EXPOSE 50051
ENTRYPOINT ["./evidence-agent"]
