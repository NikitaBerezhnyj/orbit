package hello

import (
	"net/http"
)

func HelloRoute() (string, http.HandlerFunc) {
	return "/api/hello", HelloHandler()
}
