.PHONY: build apk install fmt vet test clean

build:
	cd linux && go build -o bin/localcommd ./cmd/localcommd
	cd linux && go build -o bin/localcomm-tray ./cmd/localcomm-tray
	cd linux && go build -o bin/lctest ./cmd/lctest

apk:
	cd android && JAVA_HOME=$${JAVA_HOME:-/usr/lib/jvm/java-17-openjdk} ./gradlew assembleDebug

install:
	./linux/scripts/install.sh

fmt:
	cd linux && gofmt -w ./cmd ./internal

vet:
	cd linux && go vet ./...

test:
	cd linux && go test ./...

clean:
	rm -rf linux/bin android/app/build android/build
