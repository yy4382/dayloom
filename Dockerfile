FROM golang:1.27-alpine AS builder
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY pkg/ ./pkg/
COPY server/ ./server/

ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/dayloomd ./server/cmd/dayloomd

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata
COPY --from=builder /out/dayloomd /usr/local/bin/dayloomd

EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/dayloomd"]
