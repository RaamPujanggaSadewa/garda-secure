# Off-site backup job: restic (encrypted, deduplicated snapshots) + rclone (to
# mirror the object-storage buckets into a local staging cache) + busybox
# crond for the schedule. restic is copied from its pinned upstream image;
# rclone is built here with only the local and S3 backends (D-107). Licences and
# the source notice are in /usr/share/licenses/.
FROM restic/restic:0.20.0@sha256:93999df80d4ac6cb148e82d2ef1fe6a81996f17ff535e772723538211b31555a AS restic

FROM golang:1.26-alpine AS rclone
WORKDIR /src
COPY rclone/go.mod rclone/go.sum ./
RUN go mod download
COPY rclone/ ./
COPY --from=restic /usr/bin/restic /in/restic
# Without the -X, an unmodified release calls itself "-DEV" and the source
# notice would name a tag that does not exist.
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-w -s -X github.com/rclone/rclone/fs.VersionSuffix=" -o /out/rclone . \
 && sed -i 's/\r$//' collect-licenses.sh \
 && sh collect-licenses.sh /out/rclone /out/licenses/rclone \
 && sh collect-licenses.sh /in/restic /out/licenses/restic \
 && mkdir /out/licenses/go && cp "$(go env GOROOT)/LICENSE" /out/licenses/go/

FROM alpine:3.24

RUN apk upgrade --no-cache && apk add --no-cache ca-certificates tzdata

COPY --from=restic /usr/bin/restic /usr/local/bin/restic
COPY --from=rclone /out/rclone /usr/local/bin/rclone
COPY --from=rclone /out/licenses/ /usr/share/licenses/
COPY licenses/ /usr/share/licenses/
COPY offsite.sh entrypoint.sh offsite-health /usr/local/bin/
# Strip CR in case the scripts were checked out with Windows line endings.
RUN sed -i 's/\r$//' /usr/local/bin/offsite.sh /usr/local/bin/entrypoint.sh /usr/local/bin/offsite-health \
 && chmod 755 /usr/local/bin/offsite.sh /usr/local/bin/entrypoint.sh /usr/local/bin/offsite-health \
 && { restic version && rclone version; } > /usr/share/licenses/versions.txt \
 && cat /usr/share/licenses/versions.txt \
 && awk -F: '$1=="P"{p=$2} $1=="V"{v=$2} $1=="L"{l=substr($0,3)} $1=="c"{c=$2} /^$/{print p" "v" | "l" | "c}' \
      /lib/apk/db/installed > /usr/share/licenses/alpine-packages.txt \
 && grep -q '^busybox ' /usr/share/licenses/alpine-packages.txt

ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]
