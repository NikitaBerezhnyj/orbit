package ping

import "net/http"

func PingRoute() (string, http.HandlerFunc) {
	return "/api/ping", pingHandler
}