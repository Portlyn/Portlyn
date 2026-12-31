# Release process

A release is a tag. Pushing `v1.2.3` starts `.github/workflows/release.yml`, which does everything else.

## Before the tag

1. Add a section `## [1.2.3] - YYYY-MM-DD` to `CHANGELOG.md`, with **Upgrade notes** first. Without it the workflow stops.
2. Merge everything to `main` and wait until its workflows are green.
3. Start the new version once with a copy of a real database of the last release.

The version comes from the tag. No file names it.

## Tag

```bash
git switch main && git pull
git tag v1.2.3
git push origin v1.2.3
```

Only use `vMAJOR.MINOR.PATCH`. A tag such as `v1.2.3-rc.1` is published too, and its images become `latest`.

## What the workflow does

1. Runs `ci.yml`, `security.yml`, `codeql.yml` and `container-security.yml` on the tagged commit. Nothing is published before all of them pass.
2. Builds the dashboard and puts it into the hub.
3. Builds hub and node agent for Linux, macOS and Windows, each for amd64 and arm64.
4. Writes `checksums.txt` and the SBOM and signs the checksums with Cosign through GitHub's identity. No key is stored.
5. Creates the release on GitHub with these files, the section of the changelog and the list of pull requests.
6. Pushes `ghcr.io/portlyn/portlyn` and `ghcr.io/portlyn/portlyn-nodeagent` for amd64 and arm64 with the tags `v1.2.3`, `1.2.3`, `1.2`, `1`, `latest` and the commit.

It takes about 20 minutes. Containers that follow the tag `1` get the version with their next pull, and hubs show it within 12 hours.

## Afterwards

- `portlyn update --check` on a hub of the last release finds the version.
- `docker run --rm ghcr.io/portlyn/portlyn:1.2.3 version` prints it.

## When something goes wrong

When a check fails before step 5, nothing was published. Fix it on `main`, then delete the tag and set it again:

```bash
git push --delete origin v1.2.3 && git tag -d v1.2.3
```

After step 5 never move a tag. Release the next patch version instead.
