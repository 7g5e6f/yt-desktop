@echo off
setlocal
cd /d "%~dp0"
set "GOARCH=amd64"
set "GOOS=windows"
go run github.com/tc-hib/go-winres@v0.3.3 make --arch amd64 || exit /b 1
go test -count=1 -timeout 2m ./... || exit /b 1
go build -trimpath -buildvcs=false -ldflags="-s -w -H=windowsgui" -o YT-Desktop.exe . || exit /b 1
echo Built YT-Desktop.exe
