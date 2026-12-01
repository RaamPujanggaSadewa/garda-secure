# Off-site backup job: restic (encrypted, deduplicated snapshots) + mc (to
# mirror the object-storage buckets into a local staging cache) + busybox
# crond for the schedule. Binaries are copied from pinned upstream images.
FROM restic/restic:0.20.0@sha256:93999df80d4ac6cb148e82d2ef1fe6a81996f17ff535e772723538211b31555a AS restic
FROM pgsty/mc:RELEASE.2026-09-16T00-00-00Z@sha256:cfc83108c3abb371f8fb84d99c1fdc88f8c237e022409b0081fb7c0a3be634dd AS mc

FROM alpine:3.24

RUN apk upgrade --no-cache && apk add --no-cache ca-certificates tzdata

COPY --from=restic /usr/bin/restic /usr/local/bin/restic
# `mc` may be a symlink to `mcli` in the fork's image: copy both.
COPY --from=mc /usr/bin/mc* /usr/local/bin/
COPY offsite.sh entrypoint.sh offsite-health /usr/local/bin/
# Strip CR in case the scripts were checked out with Windows line endings.
RUN sed -i 's/\r$//' /usr/local/bin/offsite.sh /usr/local/bin/entrypoint.sh /usr/local/bin/offsite-health \
 && chmod 755 /usr/local/bin/offsite.sh /usr/local/bin/entrypoint.sh /usr/local/bin/offsite-health \
 && restic version && mc --version

ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]
