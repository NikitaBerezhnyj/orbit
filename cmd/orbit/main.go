package main

import (
	"fmt"
	"log"
	"os"

	"github.com/NikitaBerezhnyj/orbit/internal/app"
)

func main() {
    if len(os.Args) < 2 {
        fmt.Println("Usage: orbit <command> [options]")
        fmt.Println("Commands: init, dev, start")
        os.Exit(1)
    }

    cmd := os.Args[1]

    switch cmd {
    case "init":
        initCommand()
    case "dev":
        devCommand()
    case "start":
        startCommand()
    default:
        fmt.Printf("Unknown command: %s\n", cmd)
        os.Exit(1)
    }
}

func initCommand() {
    fmt.Println("Initializing new Orbit project...")
    // Тут можна генерувати skeleton проекту
    // наприклад: create folders, config file
}

func devCommand() {
    fmt.Println("Starting Orbit in dev mode (hot reload)...")
    app.RunDev()
}

func startCommand() {
    if err := app.Run(); err != nil {
        log.Fatalf("Orbit exited with error: %v", err)
    }
}
