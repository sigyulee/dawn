FROM --platform=$BUILDPLATFORM golang:1.22 AS builder

ARG TARGETOS
ARG TARGETARCH

WORKDIR /src

COPY go.mod ./
COPY main.go ./
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -buildvcs=false -trimpath -o /out/fake-agent-server ./main.go

FROM --platform=$TARGETPLATFORM alpine:3.20

RUN apk add --no-cache bash ca-certificates

COPY --from=builder /out/fake-agent-server /usr/local/bin/fake-agent-server
COPY run-eval.sh /dawn/tests/run-eval

RUN chmod +x /dawn/tests/run-eval && \
    mkdir -p /dawn/workspaces/demo /dawn/state/runs /dawn/config

EXPOSE 8080

ENTRYPOINT ["/usr/local/bin/fake-agent-server"]
