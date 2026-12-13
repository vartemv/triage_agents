# --- build ---

FROM golang:1.26.11-alpine AS build

WORKDIR /app

COPY go.mod go.sum ./

RUN go mod download
COPY cmd /app/cmd
COPY internal /app/internal

RUN CGO_ENABLED=0 go build -o /app/bin/threatintel-agent ./cmd/threatintel-agent

# --- runtime ---

FROM alpine:3.20
RUN apk add --no-cache ca-certificates
COPY --from=build /app/bin/threatintel-agent ./threatintel-agent
COPY data/reputation/ipblocklist_aggressive.csv ./data/reputation/ipblocklist_aggressive.csv

EXPOSE 50052
ENTRYPOINT ["./threatintel-agent"]