# syntax=docker/dockerfile:1

FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY main.go ./
COPY web ./web
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/deckpost .

FROM scratch
COPY --from=build /out/deckpost /deckpost
ENV PORT=18080 \
    DISPLAY_PORT=18081 \
    BIND_ADDR=0.0.0.0 \
    DATA_DIR=/data \
    MAX_LEN=280 \
    MEDIA_DIR=/media \
    IDLE_SECONDS=120 \
    IMAGE_SECONDS=10 \
    VIDEO_SECONDS=30
EXPOSE 18080 18081
VOLUME ["/data"]
ENTRYPOINT ["/deckpost"]
