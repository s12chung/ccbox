# in the container, dist/ is a throwaway tmpfs: build to the persistent /tmp there
BIN ?= $(if $(DEVCONTAINER),/tmp/ccbox,dist/ccbox)
GOARCH ?= $(shell go env GOARCH)

build:
	go run ./tools/toolsbuild -goarch $(GOARCH) -o dist/ccboxtools
	go build -o $(BIN)
	GOARCH=$(GOARCH) $(BIN) doctor tools

generate:
	go generate ./pkg/cfg
	cd tools/ccboxtools && go generate ./pkg/util/seccomputil

generate.check: generate
	git diff --exit-code -- pkg/cfg/zz_generated.toinnermodel.cfg.go tools/ccboxtools/pkg/util/seccomputil/seccomp_default.json

lint: generate lint.terms
	hadolint pkg/dockerfile/testdata/TestRender.Dockerfile
	find pkg/hostbridge/imageclipboard -name '*.js' -print0 | xargs -0 -n 1 node --check
	shellcheck docker/desktop.sh docker/web-browser docker/shims/* pkg/docker/testdata/*.sh pkg/models/cli/clitmpl/clis/claude/config/statusline.sh e2e/test_helper.bash e2e/*.bats e2e/manual/*.bats
	find pkg/models/cli/clitmpl/clis -name '*.json' -exec jq empty {} +
	find pkg/cfg/testdata docs -name '*.yaml' -exec yq '.' {} + > /dev/null
	yq -p toml -o yaml '.' pkg/docker/testdata/*.toml pkg/mise/testdata/*.toml > /dev/null

	go run ./tools/toolsbuild -goarch $(GOARCH) -o dist/ccboxtools # needed to build for lint
	golangci-lint run --fix --build-tags=docker $(TEST)
	cd tools/ccboxtools && golangci-lint run --fix $(TEST)

lint.terms:
	go run ./tools/termlint

ci: generate.check lint test
test.all: test test.docker test.e2e

test: lint
	cd tools/ccboxtools && go test -race -count=2 ./pkg/util/flock ./pkg/install # -race -count=2 for lock interplay
	cd tools/ccboxtools && go test ./...
	go test ./...
	@if [ "$$(uname -s)" = Darwin ]; then TEST_DOCKER_COUNT= make test.docker; fi # Just run on my local

# Run unit tests with docker daemon for docker specific pkgs
TEST_DOCKER_COUNT ?= -count=1
test.docker:
	go test -tags=docker $(TEST_DOCKER_COUNT) ./pkg/kit/dock ./pkg/docker

# Manual: needs the built image + network egress, so it stays out of CI.
test.e2e:
	bats e2e/

# Manual tests that require big mise installs
test.manual:
	$(BIN) exec bats e2e/manual/

docker.test: build
	make test.all
	@if [ "$$(uname -s)" = Darwin ]; then make test.manual; fi # Just run on my local

VM_NAME ?= ccbox-e2e
vm.create:
	@limactl create --name "$(VM_NAME)" --set '.mounts[0].location = "$(CURDIR)"' e2e/envs/vm.yaml

vm.test.run:
	docker ps -aq | xargs -r docker rm -f
	docker volume prune -af
	docker network prune -f
	make docker.test

vm.test: VM_COMMAND = make vm.test.run
vm.shell: VM_COMMAND = exec bash -i
vm.test vm.shell:
	@set -eu; \
	trap 'limactl stop "$(VM_NAME)"' EXIT; \
	trap 'exit 130' INT; \
	trap 'exit 143' TERM; \
	limactl start "$(VM_NAME)"; \
	limactl shell "$(VM_NAME)" -- bash -lc 'export DOCKER_HOST="unix:///var/run/docker.sock"; cd "$$HOME/repo" && $(VM_COMMAND)'

release:
	@set -eu; \
	next="$$(git tag --sort=-v:refname | awk -F. '/^v[0-9]+\.[0-9]+\.[0-9]+$$/ { printf "%s.%s.%d", $$1, $$2, $$3 + 1; exit }')"; \
	[ -n "$$next" ] || { echo "No vMAJOR.MINOR.PATCH tag found" >&2; exit 1; }; \
	printf 'Tag and push %s? [y/N] ' "$$next"; read -r answer; case "$$answer" in [yY]|[yY][eE][sS]) ;; *) echo "Release canceled"; exit 1;; esac; \
	git tag "$$next"; \
	git push origin "$$next"