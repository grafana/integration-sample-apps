FROM golang:1.27.4-alpine@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280 AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
RUN CGO_ENABLED=0 go build -o /vcsim .

FROM alpine:3.23@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2

COPY --from=build /vcsim /usr/local/bin/vcsim

RUN adduser -S vcsim
USER vcsim

EXPOSE 8989

CMD ["vcsim", "-l", "0.0.0.0:8989", "-username", "sim", "-password", "sim", "-cluster", "2", "-host", "3", "-standalone-host", "1", "-pool", "1", "-vm", "2", "-ds", "2", "-syslog", "host.docker.internal:1514"]
