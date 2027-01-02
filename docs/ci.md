# Continuous integration

[CI](../.github/workflows/ci.yaml) runs on pushes to `main`, non-draft pull
requests targeting `main` and manual dispatch from GitHub Actions. Marking a pull
request ready for review starts its checks; returning it to draft cancels an
ongoing run and skips new checks. A newer run on the same branch cancels the
previous one.

## Checks

| Job | What it runs |
| --- | --- |
| Packaging scripts | Unit tests of the packaging tool. |
| Go | Formatting, vet, unit and integration tests with the race detector. |
| Frontend | The design system copy check, the generated operation list, TypeScript, unit and integration tests. |
| Production binaries / Linux amd64, Linux arm64, macOS arm64 | Development and production builds, a clean source tree check, and the server archive. |

The server has no cgo dependency, so every platform is cross-compiled on Linux.
Archives are retained as Actions artifacts for seven days.

## Design system copy

`design-system/` is a copy of [Sienna](https://github.com/Kilantis/sienna), the
design system. `./run.sh design-system check` fails when its files differ from
the copy recorded in `design-system/SOURCE`, so a change to them must come from
Sienna.

## Contributor License Agreement

Every pull request author must be covered by the agreement signed on
[cla.kilantis.com](https://cla.kilantis.com), including on drafts. The CLA
service reports a status check on each pull request and links to the site when an
author is not covered. Branch protection on `main` requires that check.

A person signs the [individual agreement](../CLA.md). A company signs the
[corporate agreement](../CLA-corporate.md) and lists the GitHub accounts it
covers.

## Releases

Push a version tag to build and publish a version:

```sh
git tag v1.2.0
git push origin v1.2.0
```

[Release](../.github/workflows/release.yaml) first runs CI at the tagged commit,
then builds each platform with the numeric version from the tag. For `v1.2.0`,
the release contains:

```text
ordos-board-1.2.0-linux-amd64.tar.gz
ordos-board-1.2.0-linux-arm64.tar.gz
ordos-board-1.2.0-darwin-arm64.tar.gz
SHA256SUMS
```

Archives include the binary, `LICENSE`, `NOTICE`, `THIRD_PARTY_NOTICES.txt`, the
distribution guide, configuration examples and the Docker and Helm examples,
without production credentials.
macOS binaries are not Developer ID signed or notarized.

Uploads are assembled in a draft release, then published together; an existing
published release is never overwritten. A version such as `1.2.0-rc.1` creates a
prerelease; any other version becomes the repository's latest release.

To verify packaging without creating a tag or release, launch **Release** manually
with a version such as `0.0.0-ci`. It runs the same checks and builds, retains the
archives as Actions artifacts, and skips publication.

Jobs grant their GitHub token only read access to repository contents, except
the publication job, which has `contents: write`. Checkouts do not retain the
token in Git configuration. Actions are pinned by commit; Dependabot proposes
monthly updates.
