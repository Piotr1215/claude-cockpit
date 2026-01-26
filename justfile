default: install

build:
    go build -o claude-cockpit .

run: build
    ./claude-cockpit

test:
    go test -v ./...

install: build
    cp claude-cockpit ~/go/bin/
