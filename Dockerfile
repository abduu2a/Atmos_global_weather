FROM golang:1.27.4-alpine AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -mod=vendor -buildvcs=false -trimpath -ldflags="-s -w" -o /out/weather .

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S -g 10001 weather \
    && adduser -S -D -H -u 10001 -G weather weather
WORKDIR /app
COPY --from=build /out/weather /app/weather
COPY configs /app/configs
RUN mkdir -p /app/data && chown -R weather:weather /app
USER weather
EXPOSE 8080
ENTRYPOINT ["/app/weather"]
CMD ["demo"]
