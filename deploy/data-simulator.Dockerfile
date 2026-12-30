FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY internal/metrics ./internal/metrics
COPY internal/env ./internal/env
COPY internal/health ./internal/health
RUN CGO_ENABLED=0 go build -trimpath -o /probe ./internal/health/cmd/probe
COPY internal/logging ./internal/logging
COPY services/data-simulator ./services/data-simulator
RUN CGO_ENABLED=0 go build -trimpath -o /simulator ./services/data-simulator/cmd/simulator

FROM scratch
COPY --from=build /probe /probe
COPY --from=build /simulator /simulator
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
USER 65532:65532
ENTRYPOINT ["/simulator"]
