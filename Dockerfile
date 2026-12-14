FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
RUN CGO_ENABLED=0 go build -o /wallet .

FROM scratch
COPY --from=build /wallet /wallet
USER 10001
ENTRYPOINT ["/wallet"]
