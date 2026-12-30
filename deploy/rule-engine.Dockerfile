FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY docs/contracts ./docs/contracts
COPY internal/env ./internal/env
COPY internal/health ./internal/health
RUN CGO_ENABLED=0 go build -trimpath -o /probe ./internal/health/cmd/probe
COPY internal/logging ./internal/logging
COPY internal/metrics ./internal/metrics
COPY services/rule-engine ./services/rule-engine
RUN CGO_ENABLED=0 go build -trimpath -o /engine ./services/rule-engine/cmd/engine

FROM scratch
COPY --from=build /probe /probe
WORKDIR /app
COPY --from=build /engine /app/engine
USER 65532:65532
ENTRYPOINT ["/app/engine", "-listen", ":8082"]
