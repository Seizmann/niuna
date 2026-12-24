# syntax=docker/dockerfile:1

FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
ARG COMMIT=unknown
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath \
    -ldflags="-s -w \
      -X github.com/Seizmann/niuna/apps/niuna-backend/internal/buildinfo.Version=${VERSION} \
      -X github.com/Seizmann/niuna/apps/niuna-backend/internal/buildinfo.Commit=${COMMIT}" \
    -o /out/server ./cmd/server

FROM alpine:3.22
LABEL org.opencontainers.image.source="https://github.com/Seizmann/niuna"
RUN apk upgrade --no-cache \
 && apk add --no-cache ca-certificates tzdata \
 && addgroup -S app && adduser -S app -G app
WORKDIR /app
COPY --from=build /out/server /app/server
USER app:app
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
  CMD ["/app/server", "healthcheck"]
ENTRYPOINT ["/app/server"]
