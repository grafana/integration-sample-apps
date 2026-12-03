FROM golang:1.26-alpine@sha256:ecb67f987aa1a57794c91d19ade7ae0209f2f0f5496aaef9e6ae85ddf92d02ab AS build

ADD https://github.com/vmware/govmomi.git#v0.56.2 /src
WORKDIR /src/vcsim
RUN CGO_ENABLED=0 go build -buildvcs=false -o /vcsim .

FROM alpine:3.23@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2

COPY --from=build /vcsim /usr/local/bin/vcsim

RUN adduser -S vcsim
USER vcsim

EXPOSE 8989

CMD ["vcsim", "-l", "0.0.0.0:8989", "-username", "sim", "-password", "sim", "-cluster", "2", "-host", "3", "-standalone-host", "1", "-pool", "1", "-vm", "2", "-ds", "2"]
