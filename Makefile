build:
	go build -o ./bin/jarvis ./cmd/jarvis

install:
	sudo cp ./bin/jarvis /usr/local/bin