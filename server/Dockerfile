FROM golang:1.22-alpine AS build
ARG GOPROXY=https://proxy.golang.org,direct
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /family-handover ./cmd/server
FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata && adduser -D -u 10001 family && mkdir -p /data/uploads && chown -R family:family /data
COPY --from=build /family-handover /usr/local/bin/family-handover
USER family
WORKDIR /data
EXPOSE 8080
ENTRYPOINT ["family-handover"]
