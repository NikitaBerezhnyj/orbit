package health

import "net/http"

func HealthRoute() (string, http.HandlerFunc) {
	return "/health", healthHandler
}