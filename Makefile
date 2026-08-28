.PHONY: build test race vet RunSmoke count

build:
	go build ./...

test:
	go test -count=1 ./...

race:
	go test -race -count=1 ./...

vet:
	go vet ./...

RunSmoke:
	./scripts/smoke_test.sh

count:
	@files=$$(find . -name '*.go' ! -name '*_test.go' ! -path './vendor/*' ! -path './.cache/*' | wc -l | tr -d ' '); \
	lines=$$(find . -name '*.go' ! -name '*_test.go' ! -path './vendor/*' ! -path './.cache/*' -print0 | xargs -0 awk 'BEGIN{n=0} {s=$$0; sub(/^[[:space:]]+/,"",s); if(s!="" && s !~ /^\/\//) n++} END{print n}'); \
	echo "production_go_files=$$files"; echo "effective_go_lines=$$lines"; \
	test "$$files" -gt 20 -a "$$files" -lt 50; test "$$lines" -gt 2000 -a "$$lines" -lt 5000
