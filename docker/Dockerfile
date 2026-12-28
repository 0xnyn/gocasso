# ghcr.io/0xnyn/gocasso:X.Y.Z - the binary and nothing else.
#
# For drawing from a plan file: no shell, no engine, no Git. The build context
# is prepared by GoReleaser; see dockers_v2 in .goreleaser.yaml.
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5

ARG TARGETPLATFORM
COPY LICENSE NOTICE CREDITS.md THIRD_PARTY_NOTICES.md /usr/share/doc/gocasso/
COPY ${TARGETPLATFORM}/gocasso /usr/bin/gocasso

WORKDIR /work
ENTRYPOINT ["/usr/bin/gocasso"]
