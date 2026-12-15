package app

import (
	"log"

	"github.com/NikitaBerezhnyj/orbit/internal/config"
	"github.com/NikitaBerezhnyj/orbit/internal/infra/fs/watcher"
	"github.com/NikitaBerezhnyj/orbit/internal/server"
	_ "github.com/NikitaBerezhnyj/orbit/pkg/bootstrap"
)

func Run() error {
	log.Println("Orbit starting")

	cfg := config.LoadConfig()

	log.Printf("HTTP server listening on http://localhost:%s", cfg.Port)

	if err := server.StartServer(cfg); err != nil {
		return err
	}

	log.Println("Orbit stopped")
	return nil
}

func RunDev() {
    log.Println("Orbit dev mode booting...")

    cfg := config.LoadConfig()
    log.Printf("Loaded config: %+v\n", cfg)
    
    go func() {
        if err := server.StartServer(cfg); err != nil {
            log.Fatalf("Server error: %v", err)
        }
    }()
    
    go watcher.WatchFiles()

    log.Println("Watching for file changes... (press Ctrl+C to exit)")
    
    select {} 
}