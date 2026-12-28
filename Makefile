.PHONY: build test run

build: node_modules/.package-lock.json
	npm run build
	go build -buildvcs=false -trimpath -o code-reader .

node_modules/.package-lock.json: package.json package-lock.json
	npm ci --no-fund --no-audit

test: build
	go test -race -cover ./...
	go vet ./...
	npm test

run: build
	./run.sh
