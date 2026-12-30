FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY docs/contracts ./docs/contracts
COPY internal/env ./internal/env
COPY internal/health ./internal/health
COPY internal/logging ./internal/logging
COPY internal/metrics ./internal/metrics
COPY services/iot-controller ./services/iot-controller
RUN CGO_ENABLED=0 go build -trimpath -o /controller ./services/iot-controller/cmd/controller

FROM scratch
WORKDIR /app
COPY --from=build /controller /app/controller
USER 65532:65532
ENTRYPOINT ["/app/controller", "-listen", ":8080"]
