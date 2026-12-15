# SQLite through modernc.org/sqlite, without CGO

The promise is one static binary that cross-compiles from any OS and builds in a minimal Docker image. `mattn/go-sqlite3` needs CGO and a C toolchain, which breaks that, so Orbit uses the pure-Go `modernc.org/sqlite` and accepts slower raw performance, which does not matter at the target scale. Release binaries for all platforms are built with plain `go build`.
