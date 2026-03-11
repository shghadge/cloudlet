FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /bin/cloudlet ./cmd/cloudlet

FROM alpine:3.22
COPY --from=build /bin/cloudlet /bin/cloudlet
EXPOSE 8080
ENTRYPOINT ["/bin/cloudlet"]
