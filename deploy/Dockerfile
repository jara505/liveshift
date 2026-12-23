FROM golang:1.22-alpine

WORKDIR /app

ENV PORT=8080
ENV DB_HOST=postgres
ENV DB_PORT=5432
ENV DB_USER=liveshift
ENV DB_PASSWORD=liveshift
ENV DB_NAME=liveshift

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN go build -o /liveshift-api ./cmd/api/

EXPOSE 8080

CMD ["/liveshift-api"]