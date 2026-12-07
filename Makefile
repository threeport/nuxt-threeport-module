.PHONY: release

#release: Set a new version, commit, tag and push to origin. Triggers release CI, which pushes the images and creates the GitHub release.
release:
ifndef RELEASE_VERSION
	@echo "RELEASE_VERSION environment variable not set, e.g. RELEASE_VERSION=v0.1.0"
	@exit 1
endif
	@scripts/release.sh
