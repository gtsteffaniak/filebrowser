# WebDAV Filesystem Quota

## Overview

This fork adds filesystem-level quota information to FileBrowser Quantum's WebDAV endpoint. The goal is to let compatible WebDAV clients—especially Rclone—read the capacity of the filesystem behind a FileBrowser source instead of estimating capacity from the files visible over WebDAV.

The implementation was introduced in commit `3ce23f5d5` and first deployed as the locally built image `filebrowser:nas-quota-v3.0.0` on 2026-12-19.

## Exposed properties

| Property | Meaning |
|---|---|
| `DAV:quota-used-bytes` | Filesystem total minus bytes available to an unprivileged user. |
| `DAV:quota-available-bytes` | Bytes available to an unprivileged user on the backing filesystem. |

These values describe the backing filesystem, not a per-user storage allowance.

## Scope and access behavior

Quota properties are returned only for requests at the source root and only when the authenticated user's WebDAV scope includes that root. They are not returned for child directories or for users restricted to a subdirectory. This prevents these WebDAV quota properties from exposing backing-filesystem capacity and usage to users whose WebDAV scope is limited to a subdirectory. Other API endpoints may expose separate filesystem information according to their own access controls.

## Usage data and refresh behavior

The WebDAV implementation uses root filesystem usage values maintained by the indexing layer. On Linux, filesystem capacity is obtained through the filesystem-statistics helper.

The usage cache refresh interval is 2 seconds, so values can briefly lag behind a recent upload or deletion. If a filesystem usage probe fails, the last valid measurement is retained and another probe is attempted. If no valid measurement exists yet, quota properties are omitted rather than returning fabricated values.

The reported available value follows the filesystem's bytes-available-to-unprivileged-users value. The used value is calculated as total minus that available value. It can therefore differ from the `Used` column in some `df` output because filesystems may reserve blocks for privileged use.

## PROPPATCH behavior

The quota properties are read-only. Attempts to modify `DAV:quota-used-bytes` or `DAV:quota-available-bytes` are rejected with HTTP 207 Multi-Status and HTTP 403 Forbidden for the requested property.

The implementation preserves support for `DAV:lastmodified`. Its value is validated and interpreted as a Unix timestamp in seconds. Before changing the modification time, the operation checks modify permission, read-only state, user scope, and target path.

Invalid or forbidden property updates must not partially apply a mixed PROPPATCH request. A request that attempts to change a read-only quota property must not also apply a `DAV:lastmodified` change.

## Rclone compatibility

The implementation was tested with Rclone 1.76.0 against an isolated WebDAV instance before production deployment.

Example:

```powershell
rclone lsd nas:
rclone about nas:
```

`rclone about` should report the filesystem capacity returned by the WebDAV quota properties.

For FileBrowser Quantum API-token authentication, configure the WebDAV remote with the FileBrowser account name as the user and an API token as the password. Never commit or publish API tokens. Revoke or rotate a token if it is exposed.

## Build

The initial production image was built locally for Raspberry Pi 5 (`linux/arm64`) from the implementation revision `3ce23f5d5`.

- Source Dockerfile: `_docker/Dockerfile`
- Go builder image for the historical build: `golang:1.27.1-alpine`
- Project Go version: `1.27.1` (declared in `backend/go.mod`)
- Image tag: `filebrowser:nas-quota-v3.0.0`

The initial build used a temporary Dockerfile derived from `_docker/Dockerfile`. That temporary file changed the Go builder line to `FROM golang:1.27.1-alpine AS base`; the repository's `_docker/Dockerfile` was not modified. The temporary file was used to produce the version `nas-quota-v3.0.0` image and is not a permanent build change.

For a repeatable historical build, create the temporary Dockerfile from the exact implementation revision rather than using the current `HEAD`. In a clean checkout of commit `3ce23f5d5`:

```bash
sed 's/^FROM golang:alpine AS base$/FROM golang:1.27.1-alpine AS base/' \
  _docker/Dockerfile \
  > /tmp/Dockerfile.nas-quota-v3

docker buildx build \
  --platform linux/arm64 \
  --load \
  --build-arg VERSION=nas-quota-v3.0.0 \
  --build-arg REVISION=3ce23f5d5 \
  --tag filebrowser:nas-quota-v3.0.0 \
  --file /tmp/Dockerfile.nas-quota-v3 \
  .
```

Check the image metadata:

```bash
docker run --rm filebrowser:nas-quota-v3.0.0 version
```

## Tests performed

The following checks passed before production deployment:

- Full backend Go test suite: `go test ./...`.
- Targeted tests for WebDAV, indexing, and filesystem helpers.
- WebDAV PROPFIND at the source root returned quota properties.
- WebDAV PROPFIND on a child directory did not return quota properties.
- PROPPATCH attempts to modify quota properties were rejected.
- `DAV:lastmodified` behavior was checked.
- Rclone 1.76.0 was tested against an isolated instance: `rclone about`, listing, upload, deletion, directory creation, and server-side rename.
- Rclone reported the expected total, used, and available filesystem capacity.
- The production container reported `healthy` after deployment, and production `rclone about` returned filesystem capacity.

## Deployment and rollback

Use a dedicated image tag for custom builds; do not overwrite the upstream `stable` tag.

Before replacing a running container:

1. Back up the Compose file.
2. Stop the application before making a file-level backup of its SQLite database and application data.
3. Keep the existing application-data and storage mounts unchanged.
4. Validate the Compose configuration.
5. Start the new container and check its health.
6. Verify WebDAV quota behavior with `rclone about`.

For rollback, restore the previous Compose image reference and recreate the container. Keep the previous image and application-data backup until the new version has been verified.

The filesystem data directory is separate from FileBrowser application data. A deployment must not remove, recreate, or reformat the backing storage.

## Known limitations

- Quota properties describe the backing filesystem at the source root, not an individual directory's size.
- Quota values may be approximately two seconds out of date because of caching.
- If filesystem usage cannot be measured and no valid cached measurement exists, quota properties are omitted.
- The implementation reports filesystem availability, not a FileBrowser per-user quota or configured storage limit.
