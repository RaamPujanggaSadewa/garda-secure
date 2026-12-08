// Command rclone is upstream rclone with only what the off-site backup uses:
// `rclone sync` from S3 to a local directory (D-107). The official binary links
// every backend, including an LGPL-3.0 library for SMB.
package main

import (
	_ "github.com/rclone/rclone/backend/local"
	_ "github.com/rclone/rclone/backend/s3"
	"github.com/rclone/rclone/cmd"
	_ "github.com/rclone/rclone/cmd/sync"
	_ "github.com/rclone/rclone/cmd/version"
)

func main() { cmd.Main() }
