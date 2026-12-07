#!/usr/bin/env bash
#
# Cut a release: set the version, commit, tag and push to origin. Pushing the
# tag triggers .github/workflows/release.yml, which builds and pushes the
# images and creates the GitHub release. Run it through `make release`.
#
# Usage: RELEASE_VERSION=v0.1.0 scripts/release.sh
#
# Every check below mirrors one the workflow makes, so a tag the workflow would
# reject is refused here, before anything is pushed.

set -euo pipefail

version="${RELEASE_VERSION:-}"
version_file="internal/version/version.txt"
swagger_file="cmd/rest-api/main_gen.go"

die() {
  echo "error: $*" >&2
  exit 1
}

[[ -n "$version" ]] || die "RELEASE_VERSION is not set, e.g. RELEASE_VERSION=v0.1.0"

# the shapes the workflow's tag filter accepts
[[ "$version" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] \
  || die "RELEASE_VERSION '$version' must look like v1.2.3 or v1.2.3-rc.0"

cd "$(git rev-parse --show-toplevel)"

branch="$(git rev-parse --abbrev-ref HEAD)"
[[ "$branch" == "main" ]] || die "releases are cut from main, not '$branch'"

[[ -z "$(git status --porcelain)" ]] || die "the working tree is not clean"

git fetch --quiet origin main --tags
[[ "$(git rev-parse HEAD)" == "$(git rev-parse origin/main)" ]] \
  || die "main is not at origin/main: pull or push first"

if git rev-parse --quiet --verify "refs/tags/$version" >/dev/null; then
  die "tag $version already exists"
fi

read -r -p "Are you sure you want to release version $version of nuxt-threeport-module? [y/n] " ans
[[ "${ans:-n}" == "y" ]] || die "aborted"

# the installer's default image tag and the REST API version come from here
printf '%s\n' "$version" > "$version_file"

# the swagger version line in generated code; 'sdk gen' reads it back from
# version.txt, so regenerating after a release leaves it alone
tmp="$(mktemp)"
awk -v line="// @version $version" '/\/\/ @version/ { print line; next } 1' \
  "$swagger_file" > "$tmp"
cat "$tmp" > "$swagger_file"
rm -f "$tmp"

git add "$version_file" "$swagger_file"
git commit -s -m "release: cut version $version"
git tag "$version"

# push explicit refs: `git push --tags` would push every local tag
git push --atomic origin main "refs/tags/$version"

echo "version $version released"
