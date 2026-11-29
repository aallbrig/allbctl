# Compatibility shim. The source of truth for every build, test and quality
# target is Taskfile.yml (+ taskfiles/*.yml) — it runs unchanged on Linux,
# macOS, WSL and Windows, which Make does not. These targets only forward so
# that `make <target>` muscle memory keeps working.
#
# Install Task: https://taskfile.dev/installation/   List targets: task --list

TARGETS := build install build-all docker-build docker-run vagrant-test-windows \
           gen-docs docs-check test lint fmt fmt-check vet ci dev setup clean

.PHONY: $(TARGETS) check-docs ci-local install-local install-dependencies \
        build-linux build-mac build-windows help

help:
	@task --list

$(TARGETS):
	@task $@

# Historical aliases.
check-docs:
	@task docs-check

ci-local:
	@task ci

install-local:
	@task install

install-dependencies:
	@task tools:install

build-linux build-mac build-windows:
	@task build-all
