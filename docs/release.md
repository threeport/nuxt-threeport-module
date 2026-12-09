# Releasing

Pushing a version tag to a commit on `main` releases the module. No manual
steps follow the push. [`release.yml`](../.github/workflows/release.yml):

1. Refuses the tag unless its commit is on `main` and the tag equals the
   contents of `internal/version/version.txt`. This runs first, before anything
   is pushed. The installer's default image tag comes from `version.txt`, so a
   mismatch would ship an installer that points at a tag that does not exist.
2. Builds the images, one architecture per runner. Two jobs, `build-amd64` and
   `build-arm64`, each run `mage build:allImages` for their architecture and
   push every component to `ghcr.io/threeport/<image>:<tag>-<arch>`:
   - `threeport-nuxt-rest-api`
   - `threeport-nuxt-database-migrator`
   - `threeport-nuxt-nuxt-controller`
   - `threeport-nuxt-plugin`, which runs in the control plane's module install
     job when a control plane upgrade installs the module. `tptctl nuxt
     install` does not pull it, but that upgrade fails without it.

   The two architectures are built on separate runners because the module's
   dependencies include the generated Pulumi cloud SDKs, which need several GB
   to compile. Compiling both at once exhausts a 16 GB runner's memory. Each job
   also caps the Go compile workers with `PARALLEL_GO_BUILD`.
3. Once both builds pass, runs `mage package:allManifests` in the `manifest`
   job. It stitches each image's two per-architecture tags into a multi-arch
   manifest list at `ghcr.io/threeport/<image>:<tag>`, which is the tag the
   installer uses. The `<tag>-amd64` and `<tag>-arm64` tags stay in the
   registry next to it. They are tags of the same four packages, not new
   packages.

   Each image carries the OCI labels `org.opencontainers.image.version` (the
   tag, without the architecture suffix), `.revision` (the commit) and
   `.created`. `.created` differs by a few minutes between the two
   architectures, because each build job stamps its own start time.
4. Creates a GitHub release for the tag with generated release notes. A tag
   containing `-`, such as `v0.1.0-rc.0`, is marked as a prerelease.

The release is created last, after the manifests, so that a failed image build
never leaves a release entry that has no images. No binaries are attached to the
release.

## Cutting a release

Merge everything for the release to `main` and pull it. Then, from `main`:

```bash
RELEASE_VERSION=v0.1.0 make release
```

For a release candidate, use an `-rc.N` suffix, for example
`RELEASE_VERSION=v0.1.0-rc.0 make release`. Candidates are cut from `main` too:
the workflow rejects a tag that is not on `main`.

`make release` runs [`scripts/release.sh`](../scripts/release.sh), which:

* checks the version looks like `v1.2.3` or `v1.2.3-rc.0`, you are on `main`
  with a clean tree and at `origin/main`, and the tag does not exist yet
* asks for confirmation
* writes the version to `internal/version/version.txt`
* updates the `// @version` line in `cmd/rest-api/main_gen.go`
* commits as `release: cut version <version>`
* tags the commit and pushes the commit and the tag

`internal/version/version.txt` is what the released binaries report, for
example with `tptctl nuxt version`, and what `tptctl nuxt install` uses as its
default image tag. The default image namespace is `ghcr.io/threeport`.

## Checking a release

Follow the run under the Actions tab. When it is green, check each image lists
both architectures and the labels:

```bash
docker buildx imagetools inspect ghcr.io/threeport/threeport-nuxt-rest-api:v0.1.0
```

Repeat for the other three images. The output lists `linux/amd64` and
`linux/arm64`. It also lists two `unknown/unknown` entries. Those are buildx's
provenance attestations, not platforms.

## Failed release CI

Fix the problem and merge the fix to `main`. Then delete the tag and cut it
again on the fixed commit.

A release is a new commit, so it cannot be re-cut with `make release` while
`version.txt` already says that version. Move the tag by hand:

```bash
git tag -d v0.1.0
git push --delete origin v0.1.0
git checkout main && git pull
# `version.txt` must still say v0.1.0 on the commit you tag
git tag v0.1.0
git push origin v0.1.0
```

If the tag was rejected because it did not match `version.txt`, or was not on
`main`, no images were pushed and no release was created. Fix that, then delete
and re-push the tag as above.

If a job failed for a reason that is not the commit, such as a registry error or
a runner that was lost, use "Re-run failed jobs" on the run in the Actions tab.
Only the failed jobs and the jobs after them run again:

* if one `build-<arch>` job failed, only that architecture is rebuilt. The
  other keeps the `<tag>-<arch>` images it already pushed, and `manifest` reads
  them from the registry. Then `manifest` and `release` run.
* if `manifest` failed, only it and `release` run. Nothing is rebuilt.
* if `release` failed, only it runs. Nothing is rebuilt. If a release for the tag
  already exists, delete it first with `gh release delete v0.1.0`.

If a `build-<arch>` job was killed or lost partway through its build, with a
message such as "The hosted runner lost communication with the server", suspect
memory. Peak memory of a build is about 11 GiB of the runner's 16 GB. Lower
`PARALLEL_GO_BUILD` from `"2"` to `"1"` in
[`release.yml`](../.github/workflows/release.yml), merge that to `main`, and move
the tag as above. A re-run of the failed job uses the same commit, so it does
not pick up the change.

Take care before moving a tag that was released. Pushing the tag again replaces
the images it names, the `<tag>-<arch>` tags included, and anyone who has pulled
them keeps the old ones. Cut a new version instead once people may have
installed it.

## One-time GHCR setup

GHCR creates new packages as private. After the first release, a maintainer
with admin rights on the `threeport` organization must make each of the four
packages public. Until then an anonymous pull fails.

If the push to `ghcr.io/threeport` fails with a 403:

* check the `threeport` organization's package settings, which control whether
  Actions may create packages
* check whether a package of the same name already exists without being linked
  to this repository. If it does, give this repository write access under the
  package's "Manage Actions access" setting.
