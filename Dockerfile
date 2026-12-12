FROM golang:1.27-alpine AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY gen ./gen
ARG SERVICE
RUN test -n "$SERVICE" && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/service ./cmd/${SERVICE}
RUN mkdir -p /out/book-images

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /out/service /service
COPY --from=build --chown=65532:65532 /out/book-images /var/lib/bookstore/images
EXPOSE 8080 50051
ENTRYPOINT ["/service"]
