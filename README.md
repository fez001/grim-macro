# SpawnDetector

A Windows spawn-detection macro written in Go. The full user guide is in [README.txt](README.txt).

## Layout

- `source/` – Go source, tests, icon and resources (`go.mod` module `spawndetector`)
- `README.txt` – user guide shipped with the app
- `SpawnDetector.exe` – built v4.8 app (Windows)

## Download

The built app is [`SpawnDetector.exe`](SpawnDetector.exe) in the repo root.

## Build

```
cd source
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-H windowsgui" -o SpawnDetector.exe .
```

Tests run on any OS: `cd source && go test .` (clip-based tests skip when no clips are present).
