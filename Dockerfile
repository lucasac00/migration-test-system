FROM golang:1.22-alpine AS builder

WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /stock-service .

FROM alpine:latest
WORKDIR /app
COPY --from=builder /stock-service /app/stock-service
COPY static/ /app/static/

EXPOSE 8080
CMD ["/app/stock-service"]
